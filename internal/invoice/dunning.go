package invoice

import (
	"bytes"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"billbird/internal/money"
	"billbird/internal/pdfa"
	"billbird/internal/store"
)

// RenderDunning zeichnet eine Zahlungserinnerung bzw. Mahnung im selben Briefformat wie die Rechnung.
// Das Schreiben ist ein PDF/A-3b (ohne Anhang), geeignet zur Langzeitarchivierung.
func RenderDunning(d *store.Dunning, inv *store.Invoice, s store.Settings) ([]byte, error) {
	raw, err := renderDunning(d, inv, s, nil)
	if err != nil {
		return nil, err
	}
	return pdfa.Convert(raw, pdfa.Meta{Title: d.Name() + " zur Rechnung " + inv.Number, Author: s.CompanyName, Created: createdAt(d.CreatedAt)})
}

func renderDunning(d *store.Dunning, inv *store.Invoice, s store.Settings, sink func(string)) ([]byte, error) {
	title := d.Name()
	info := []kv{
		{"Datum", germanDate(d.IssueDate)},
		{"Rechnung Nr.", inv.Number},
		{"Rechnungsdatum", germanDate(inv.IssueDate)},
	}
	if inv.CustNumber != "" {
		info = append(info, kv{"Kundennummer", inv.CustNumber})
	}
	for _, f := range inv.DocFields() {
		info = append(info, kv{f.Label, f.Value})
	}
	info = append(info, kv{"Zahlbar bis", germanDate(d.DueDate)})
	l := newLetter(s, title, "zu "+inv.Number, recipient(inv), info, false, sink)
	p, tr := l.p, l.tr
	if t, err := time.Parse(time.RFC3339, d.CreatedAt); err == nil {
		p.SetCreationDate(t)
		p.SetModificationDate(t)
	}

	p.SetXY(left, 105)
	p.SetFont("Sans", "B", 13)
	p.MultiCell(width, 6, tr(title+" zur Rechnung "+inv.Number), "", "L", false)
	p.Ln(3)
	p.SetFont("Sans", "", 10)
	if text := strings.TrimSpace(d.Text); text != "" {
		p.MultiCell(width, 5, tr(text), "", "L", false)
		p.Ln(5)
	}

	// Aufstellung
	_, pageH := p.GetPageSize()
	if p.GetY() > pageH-85 {
		p.AddPage()
	}
	row := func(label, value string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		p.SetFont("Sans", style, 10)
		p.SetX(left + width - 115)
		p.CellFormat(85, 5.5, tr(label), "", 0, "L", false, 0, "")
		p.CellFormat(30, 5.5, tr(value), "", 1, "R", false, 0, "")
	}
	top := p.GetY()
	row("Rechnung "+inv.Number+" vom "+germanDate(inv.IssueDate), money.EUR(inv.GrossCents), false)
	if paid := inv.GrossCents - d.OpenCents; paid != 0 {
		row("bereits gezahlt", money.EUR(-paid), false)
	}
	if d.FeesBeforeCents > 0 {
		row("Mahngebühren aus früheren Schreiben", money.EUR(d.FeesBeforeCents), false)
	}
	if d.FeeCents > 0 {
		row("Mahngebühr "+title, money.EUR(d.FeeCents), false)
	}
	p.SetDrawColor(120, 120, 120)
	p.Line(left+width-115, p.GetY()+0.5, left+width, p.GetY()+0.5)
	p.Ln(1)
	row("Zu zahlen bis "+germanDate(d.DueDate), money.EUR(d.TotalCents()), true)
	bottom := p.GetY()

	if s.IBAN != "" && !s.HideGiroCode {
		if png := giroCode(s, d.TotalCents(), inv.Number); png != nil {
			p.RegisterImageOptionsReader("girocode", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(png))
			p.ImageOptions("girocode", left, top, 24, 24, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
			if b := top + 26; b > bottom {
				bottom = b
			}
		}
	}
	p.SetY(bottom + 4)
	p.SetFont("Sans", "", 9)
	p.MultiCell(width, 4.5, tr("Bitte geben Sie bei der Überweisung die Rechnungsnummer "+inv.Number+" an."), "", "L", false)
	if d.FeesCents() > 0 {
		p.MultiCell(width, 4.5, tr("Mahngebühren enthalten keine Umsatzsteuer."), "", "L", false)
	}

	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
