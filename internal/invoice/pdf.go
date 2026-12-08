package invoice

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"billbird/internal/epc"
	"billbird/internal/money"
	"billbird/internal/pdfa"
	"billbird/internal/store"
)

func germanDate(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.Format("02.01.2006")
}

func Title(inv *store.Invoice) string {
	switch inv.Kind {
	case "cancellation":
		return "Stornorechnung"
	case "quote":
		return "Angebot"
	}
	return store.DocTypeLabel(inv.DocType)
}

// Render erzeugt beim Festschreiben PDF und XML. Das PDF ist ein PDF/A-3b mit dem XML als eingebetteter
// factur-x.xml, also eine E-Rechnung im Format ZUGFeRD 2 / Factur-X (Profil EN 16931).
func Render(inv *store.Invoice, s store.Settings) (pdf, xml []byte, err error) {
	xml, err = BuildCII(inv, s)
	if err != nil {
		return nil, nil, err
	}
	raw, err := renderPDF(inv, s, false, nil)
	if err != nil {
		return nil, nil, err
	}
	pdf, err = pdfa.Convert(raw, pdfa.Meta{Title: Title(inv) + " " + inv.Number, Author: s.CompanyName,
		Created: createdAt(inv.FinalizedAt), FacturX: xml, Profile: "EN 16931"})
	return pdf, xml, err
}

// createdAt ist der Erstellungszeitpunkt im PDF (Festschreiben bzw. jetzt).
func createdAt(ts string) time.Time {
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t
	}
	return time.Now()
}

// ReplacePlaceholders füllt {nummer}, {betrag}, {faellig}, {bezahlt}, {datum} und bei Angeboten {gueltig}.
func ReplacePlaceholders(text string, inv *store.Invoice) string {
	return strings.NewReplacer(
		"{nummer}", inv.Number,
		"{betrag}", money.EUR(inv.GrossCents),
		"{faellig}", germanDate(inv.DueDate),
		"{bezahlt}", germanDate(inv.PaidAt),
		"{datum}", germanDate(inv.IssueDate),
		"{gueltig}", germanDate(inv.DueDate),
		"{skonto}", SkontoText(inv),
	).Replace(text)
}

// RenderPDF zeichnet die Rechnung im Layout nach DIN 5008 (Fensterumschlag), ohne E-Rechnung
// (für die Vorschau von Entwürfen).
func RenderPDF(inv *store.Invoice, s store.Settings, draft bool) ([]byte, error) {
	return renderPDF(inv, s, draft, nil)
}

// renderPDF schreibt mit sink != nil jeden ausgegebenen Text zusätzlich dorthin
// (Tests prüfen damit die Pflichtangaben, ohne das PDF zu zerlegen).
func renderPDF(inv *store.Invoice, s store.Settings, draft bool, sink func(string)) ([]byte, error) {
	title := Title(inv)
	number := inv.Number
	if number == "" {
		number = "(Entwurf)"
	}
	// Infoblock rechts
	info := []kv{
		{title + " Nr.", number},
		{"Datum", germanDate(orToday(inv.IssueDate))},
	}
	if inv.CustNumber != "" {
		info = append(info, kv{"Kundennummer", inv.CustNumber})
	}
	switch {
	case inv.Kind == "quote":
		if inv.ServiceTo != "" && inv.ServiceTo != inv.ServiceFrom {
			info = append(info, kv{"Leistungszeitraum", germanDate(inv.ServiceFrom) + " – " + germanDate(inv.ServiceTo)})
		} else if inv.ServiceFrom != "" {
			info = append(info, kv{"Leistungsdatum", germanDate(inv.ServiceFrom)})
		}
		if inv.DueDate != "" {
			info = append(info, kv{"Gültig bis", germanDate(inv.DueDate)})
		}
	case inv.IsDeposit():
		// Anzahlung vor der Leistung: kein Leistungsdatum unterstellen, geplanter Zeitraum nur als Hinweis
		switch {
		case inv.ServiceTo != "" && inv.ServiceTo != inv.ServiceFrom:
			info = append(info, kv{"Leistung voraussichtl.", germanDate(inv.ServiceFrom) + " – " + germanDate(inv.ServiceTo)})
		case inv.ServiceFrom != "":
			info = append(info, kv{"Leistung voraussichtl.", germanDate(inv.ServiceFrom)})
		}
	case inv.ServiceTo != "" && inv.ServiceTo != inv.ServiceFrom:
		info = append(info, kv{"Leistungszeitraum", germanDate(inv.ServiceFrom) + " – " + germanDate(inv.ServiceTo)})
	case inv.ServiceFrom != "":
		info = append(info, kv{"Leistungsdatum", germanDate(inv.ServiceFrom)})
	default:
		info = append(info, kv{"Leistungsdatum", "entspricht Rechnungsdatum"})
	}
	if inv.CancelsNumber != "" {
		info = append(info, kv{"Zu Rechnung", inv.CancelsNumber + " vom " + germanDate(inv.CancelsDate)})
	}
	if inv.CustVatID != "" {
		info = append(info, kv{"Ihre USt-IdNr.", inv.CustVatID})
	}
	if inv.CustBuyerRef != "" {
		info = append(info, kv{"Ihre Referenz", inv.CustBuyerRef})
	}
	for _, f := range inv.DocFields() {
		info = append(info, kv{f.Label, f.Value})
	}
	l := newLetter(s, title, number, recipient(inv), info, draft, sink)
	p, tr, gray, black := l.p, l.tr, l.gray, l.black
	if inv.FinalizedAt != "" {
		if t, err := time.Parse(time.RFC3339, inv.FinalizedAt); err == nil {
			p.SetCreationDate(t)
			p.SetModificationDate(t)
		}
	}

	// Betreff und Einleitung
	p.SetXY(left, 105)
	p.SetFont("Sans", "B", 13)
	subject := inv.Subject
	if subject == "" {
		subject = title + " " + number
	}
	p.MultiCell(width, 6, tr(subject), "", "L", false)
	p.Ln(3)
	p.SetFont("Sans", "", 10)
	if intro := strings.TrimSpace(ReplacePlaceholders(inv.Intro, inv)); intro != "" {
		p.MultiCell(width, 5, tr(intro), "", "L", false)
		p.Ln(4)
	}

	// Positionstabelle
	showTax := !inv.SmallBusiness && len(inv.TaxGroups()) > 1
	type col struct {
		t     string
		w     float64
		align string
	}
	priceHead, totalHead := "Einzelpreis", "Gesamt"
	if inv.PricesGross && !inv.SmallBusiness {
		priceHead, totalHead = "Preis brutto", "Gesamt brutto"
	}
	cols := []col{{"Pos.", 10, "L"}, {"Beschreibung", 81, "L"}, {"Menge", 18, "R"}, {"Einheit", 16, "L"}, {priceHead, 25, "R"}}
	if showTax {
		cols[1].w -= 12
		cols = append(cols, col{"USt.", 12, "R"})
	}
	showDisc := inv.HasLineDiscount()
	if showDisc {
		cols[1].w -= 14
		cols = append(cols, col{"Rabatt", 14, "R"})
	}
	cols = append(cols, col{totalHead, 25, "R"})
	header := func() {
		p.SetFont("Sans", "B", 9)
		p.SetFillColor(240, 242, 245)
		for _, c := range cols {
			p.CellFormat(c.w, 7, tr(c.t), "", 0, c.align, true, 0, "")
		}
		p.Ln(-1)
		p.SetFont("Sans", "", 9.5)
	}
	header()
	_, pageH := p.GetPageSize()
	for _, it := range inv.Items {
		lines := p.SplitLines([]byte(tr(it.Description)), cols[1].w-2)
		h := float64(len(lines))*4.6 + 2.4
		if p.GetY()+h > pageH-38 {
			p.AddPage()
			header()
		}
		y0 := p.GetY()
		vals := []string{fmt.Sprint(it.Pos), "", money.FormatTrim(it.QtyMilli, 3), it.Unit, money.EUR(it.PriceCents)}
		if showTax {
			vals = append(vals, money.Rate(it.RateBP))
		}
		if showDisc {
			d := ""
			if it.DiscountBP != 0 {
				d = money.Rate(it.DiscountBP)
			}
			vals = append(vals, d)
		}
		vals = append(vals, money.EUR(it.LineAmount()))
		x := left
		for i, c := range cols {
			p.SetXY(x, y0+1.2)
			if i == 1 {
				p.MultiCell(c.w-2, 4.6, tr(it.Description), "", "L", false)
			} else {
				p.CellFormat(c.w, 4.6, tr(vals[i]), "", 0, c.align, false, 0, "")
			}
			x += c.w
		}
		p.SetY(y0 + h)
		p.SetDrawColor(225, 225, 225)
		p.Line(left, p.GetY(), left+width, p.GetY())
	}

	// Summen
	p.Ln(3)
	if p.GetY() > pageH-70 {
		p.AddPage()
	}
	sumTop := p.GetY()
	sum := func(label, value string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		p.SetFont("Sans", style, 10)
		p.SetX(left + width - 95)
		p.CellFormat(65, 5.5, tr(label), "", 0, "L", false, 0, "")
		p.CellFormat(30, 5.5, tr(value), "", 1, "R", false, 0, "")
	}
	if inv.DiscountBP != 0 {
		label := "Zwischensumme"
		if inv.PricesGross && !inv.SmallBusiness {
			label = "Zwischensumme brutto"
		}
		sum(label, money.EUR(inv.Subtotal()), false)
		sum("abzgl. "+money.Rate(inv.DiscountBP)+" Rabatt", money.EUR(inv.TotalDiscount()), false)
	}
	if inv.SmallBusiness {
		sum("Gesamtbetrag", money.EUR(inv.GrossCents), true)
	} else {
		sum("Summe netto", money.EUR(inv.NetCents), false)
		for _, g := range inv.TaxGroups() {
			sum(fmt.Sprintf("Umsatzsteuer %s auf %s", money.Rate(g.RateBP), money.EUR(g.Base)), money.EUR(g.Tax), false)
		}
		p.SetDrawColor(120, 120, 120)
		p.Line(left+width-95, p.GetY()+0.5, left+width, p.GetY()+0.5)
		p.Ln(1)
		sum("Gesamtbetrag", money.EUR(inv.GrossCents), true)
	}
	sumBottom := p.GetY()

	// GiroCode (EPC-QR) links neben den Summen, nur für offene Rechnungen
	if inv.Kind == "invoice" && inv.PaidAt == "" && inv.GrossCents > 0 && s.IBAN != "" && !s.HideGiroCode {
		if png := giroCode(s, inv.GrossCents, inv.Number); png != nil {
			p.RegisterImageOptionsReader("girocode", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(png))
			p.ImageOptions("girocode", left, sumTop, 24, 24, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
			p.SetXY(left+26, sumTop+7)
			p.SetFont("Sans", "", 7.5)
			gray()
			p.MultiCell(45, 3.6, tr("GiroCode: mit der Banking-App scannen und bequem überweisen."), "", "L", false)
			black()
			if b := sumTop + 26; b > sumBottom {
				sumBottom = b
			}
		}
	}
	p.SetY(sumBottom + 4)

	if len(inv.Deposits) > 0 {
		depositTable(l, inv)
	}
	if inv.IsDeposit() {
		p.SetFont("Sans", "", 9)
		p.MultiCell(width, 4.5, tr("Abschlagsrechnung über eine Anzahlung vor bzw. während der Leistung. Der Betrag wird in der Schlussrechnung abgezogen."), "", "L", false)
		p.Ln(2)
	}

	p.SetFont("Sans", "", 9)
	if inv.SmallBusiness {
		p.MultiCell(width, 4.5, tr("Gemäß § 19 UStG wird keine Umsatzsteuer berechnet."), "", "L", false)
		p.Ln(2)
	} else {
		// Hinweis auf die Steuerbefreiung der 0-%-Positionen (§ 14 Abs. 4 Satz 1 Nr. 8 UStG)
		if inv.TaxExemptNote != "" {
			p.MultiCell(width, 4.5, tr(inv.TaxExemptNote), "", "L", false)
			p.Ln(2)
		}
		if inv.PricesGross {
			p.MultiCell(width, 4.5, tr("Alle Preise enthalten die gesetzliche Umsatzsteuer; sie ist oben je Steuersatz ausgewiesen."), "", "L", false)
			p.Ln(2)
		}
	}
	p.SetFont("Sans", "", 10)
	// Skonto ist eine im Voraus vereinbarte Minderung des Entgelts und gehört auf die Rechnung (§ 14 Abs. 4 Nr. 7 UStG)
	if t := SkontoText(inv); t != "" {
		p.MultiCell(width, 5, tr(t), "", "L", false)
		p.Ln(2)
	}
	if closing := strings.TrimSpace(ReplacePlaceholders(inv.Closing, inv)); closing != "" {
		p.MultiCell(width, 5, tr(closing), "", "L", false)
	}

	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// giroCode erzeugt einen EPC-QR-Code (SEPA-Überweisung, Version 002).
func giroCode(s store.Settings, cents int64, reference string) []byte {
	png, err := epc.PNG(epc.Transfer{Name: s.CompanyName, IBAN: s.IBAN, BIC: s.BIC, Cents: cents, Reference: reference})
	if err != nil {
		return nil
	}
	return png
}

func orToday(d string) string {
	if d == "" {
		return store.Today()
	}
	return d
}

func nonEmpty(prefix, v string) string {
	if v == "" {
		return ""
	}
	return prefix + v
}

func joinNonEmpty(parts []string, sep string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func countryName(code string) string {
	names := map[string]string{"AT": "Österreich", "CH": "Schweiz", "LU": "Luxemburg", "NL": "Niederlande", "BE": "Belgien",
		"FR": "Frankreich", "IT": "Italien", "ES": "Spanien", "PL": "Polen", "DK": "Dänemark", "GB": "Vereinigtes Königreich", "US": "USA"}
	if n, ok := names[code]; ok {
		return n
	}
	return code
}

// SkontoText ist der Hinweis auf das Skonto für PDF und E-Mail ("" ohne Skonto oder bei bezahlten Rechnungen).
func SkontoText(inv *store.Invoice) string {
	if !inv.HasSkonto() || inv.Kind != "invoice" || inv.PaidAt != "" || inv.SkontoDate() == "" {
		return ""
	}
	return fmt.Sprintf("Bei Zahlung bis zum %s können Sie %s Skonto (%s) abziehen und %s überweisen.",
		germanDate(inv.SkontoDate()), money.Rate(inv.SkontoBP), money.EUR(inv.SkontoCents()), money.EUR(inv.SkontoPayCents()))
}

// depositTable ist die Aufstellung der Schlussrechnung (§ 14 Abs. 5 Satz 2 UStG): gesamte Leistung, die abgezogenen
// Abschläge mit ihrer Umsatzsteuer und der verbleibende Betrag dieser Rechnung. Die Gesamtleistung ist die Summe aus
// Rest und Abschlägen (siehe Invoice.OverallTotals), so geht die Aufstellung centgenau auf.
func depositTable(l *letter, inv *store.Invoice) {
	p, tr := l.p, l.tr
	_, pageH := p.GetPageSize()
	if p.GetY()+float64(len(inv.Deposits)+4)*5.5 > pageH-38 {
		p.AddPage()
	}
	p.SetFont("Sans", "B", 10)
	p.CellFormat(width, 6, tr("Aufstellung der Abschläge"), "", 1, "L", false, 0, "")
	cols := []float64{width - 81, 27, 27, 27}
	heads := []string{"", "netto", "USt.", "brutto"}
	if inv.SmallBusiness {
		cols, heads = []float64{width - 30, 30}, []string{"", "Betrag"}
	}
	row := func(style, label string, net, tax, gross int64) {
		p.SetFont("Sans", style, 9.5)
		vals := []string{label, money.EUR(net), money.EUR(tax), money.EUR(gross)}
		if inv.SmallBusiness {
			vals = []string{label, money.EUR(gross)}
		}
		for i, w := range cols {
			align := "R"
			if i == 0 {
				align = "L"
			}
			p.CellFormat(w, 5.5, tr(vals[i]), "", 0, align, false, 0, "")
		}
		p.Ln(-1)
	}
	p.SetFont("Sans", "B", 9)
	p.SetFillColor(240, 242, 245)
	for i, w := range cols {
		align := "R"
		if i == 0 {
			align = "L"
		}
		p.CellFormat(w, 6, tr(heads[i]), "", 0, align, true, 0, "")
	}
	p.Ln(-1)
	n, t, g := inv.OverallTotals()
	row("", "Gesamte Leistung", n, t, g)
	for _, d := range inv.Deposits {
		row("", "abzgl. Abschlagsrechnung "+d.Number+" vom "+germanDate(d.IssueDate), -d.NetCents, -d.TaxCents, -d.GrossCents)
	}
	p.SetDrawColor(120, 120, 120)
	p.Line(left, p.GetY()+0.5, left+width, p.GetY()+0.5)
	p.Ln(1)
	row("B", "Verbleibender Betrag dieser Rechnung", inv.NetCents, inv.TaxCents, inv.GrossCents)
	p.Ln(3)
}
