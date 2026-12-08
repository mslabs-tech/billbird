package invoice

import (
	"strings"
	"testing"

	"billbird/internal/einvoice"
	"billbird/internal/store"
)

func pdfText(t *testing.T, inv *store.Invoice, s store.Settings) string {
	t.Helper()
	var b strings.Builder
	if _, err := renderPDF(inv, s, false, func(x string) { b.WriteString(x + "\n") }); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func mustContain(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%s: %q fehlt", what, p)
		}
	}
}

// Pflichtangaben nach § 14 Abs. 4 UStG auf dem PDF (Regelbesteuerung, zwei Steuersätze).
func TestPDFMandatoryFields(t *testing.T) {
	inv, s := sample()
	// sample: 490,00 + 3,5 × 85,00 = 297,50 → 787,50 zu 19 %; 2 × 24,90 = 49,80 zu 7 %
	if inv.NetCents != 83730 || inv.TaxCents != 14963+349 || inv.GrossCents != 83730+15312 {
		t.Fatalf("Beträge: %d/%d/%d", inv.NetCents, inv.TaxCents, inv.GrossCents)
	}
	txt := pdfText(t, inv, s)
	mustContain(t, "Nr. 1 leistender Unternehmer", txt, "Muster Wetterdienst", "Hauptstraße 1", "12345 Musterstadt")
	mustContain(t, "Nr. 1 Leistungsempfänger", txt, "Beispiel Medien GmbH", "Am Markt 5", "54321 Köln")
	mustContain(t, "Nr. 2 Steuernummer/USt-IdNr.", txt, "123/456/78901", "DE123456789")
	mustContain(t, "Nr. 3 Ausstellungsdatum", txt, "07.12.2026")
	mustContain(t, "Nr. 4 Rechnungsnummer", txt, "RE-2026-0042")
	mustContain(t, "Nr. 5 Menge und Art", txt, "Werbebanner Startseite", "3,5", "Std.", "Fachbuch Meteorologie")
	mustContain(t, "Nr. 6 Leistungszeitraum", txt, "01.11.2026 – 30.11.2026")
	mustContain(t, "Nr. 7/8 Entgelt, Steuersatz und -betrag je Satz", txt,
		"Summe netto", "837,30 €", "Umsatzsteuer 19 % auf 787,50 €", "149,63 €", "Umsatzsteuer 7 % auf 49,80 €", "3,49 €", "Gesamtbetrag", "990,42 €")
	if strings.Contains(txt, "§ 19") {
		t.Error("§ 19-Hinweis bei Regelbesteuerung")
	}
}

func TestPDFSmallBusiness(t *testing.T) {
	inv, s := sample()
	inv.SmallBusiness = true
	s.SmallBusiness, s.VatID = true, ""
	inv.Recalc()
	txt := pdfText(t, inv, s)
	mustContain(t, "Kleinunternehmer", txt, "Gemäß § 19 UStG wird keine Umsatzsteuer berechnet.", "123/456/78901", "Gesamtbetrag", "837,30 €")
	if strings.Contains(txt, "Umsatzsteuer 19 %") || strings.Contains(txt, "Summe netto") {
		t.Error("Kleinunternehmer-Rechnung weist Umsatzsteuer aus")
	}
}

func TestPDFCancellation(t *testing.T) {
	inv, s := sample()
	inv.Kind, inv.Number, inv.CancelsNumber, inv.CancelsDate = "cancellation", "RE-2026-0043", "RE-2026-0042", "2026-12-07"
	for i := range inv.Items {
		inv.Items[i].QtyMilli = -inv.Items[i].QtyMilli
	}
	inv.Recalc()
	txt := pdfText(t, inv, s)
	mustContain(t, "Storno", txt, "Stornorechnung", "RE-2026-0043", "Zu Rechnung", "RE-2026-0042 vom 07.12.2026", "-990,42 €")
}

// Die E-Rechnung enthält dieselben Werte wie das PDF (gelesen mit dem eigenen Parser).
func TestCIIMatchesInvoice(t *testing.T) {
	inv, s := sample()
	x, err := BuildCII(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	e, err := einvoice.ParseXML(x)
	if err != nil {
		t.Fatal(err)
	}
	if e.Number != "RE-2026-0042" || e.TypeCode != "380" || e.IssueDate != "2026-12-07" || e.DueDate != "2026-12-21" ||
		e.ServiceFrom != "2026-11-01" || e.ServiceTo != "2026-11-30" || e.Currency != "EUR" {
		t.Errorf("Kopf: %+v", e)
	}
	if e.SellerName != s.CompanyName || e.SellerVatID != "DE123456789" || e.SellerTaxNo != "123/456/78901" || e.BuyerName != inv.CustName {
		t.Errorf("Parteien: %q %q %q %q", e.SellerName, e.SellerVatID, e.SellerTaxNo, e.BuyerName)
	}
	if e.NetCents != 83730 || e.TaxCents != 15312 || e.GrossCents != 99042 || e.PayableCents != 99042 {
		t.Errorf("Summen: %d/%d/%d/%d", e.NetCents, e.TaxCents, e.GrossCents, e.PayableCents)
	}
	if len(e.Taxes) != 2 || e.Taxes[0].Category != "S" || e.Taxes[0].BaseCents != 78750 || e.Taxes[0].TaxCents != 14963 ||
		e.Taxes[1].BaseCents != 4980 || e.Taxes[1].TaxCents != 349 {
		t.Errorf("Steuern: %+v", e.Taxes)
	}
	if len(e.Lines) != 3 || e.Lines[1].NetCents != 29750 || e.Lines[1].Quantity != "3.500" {
		t.Errorf("Positionen: %+v", e.Lines)
	}
	if e.IBAN != "DE02120300000000202051" {
		t.Errorf("IBAN %q", e.IBAN)
	}

	// Kleinunternehmer: Kategorie E, 0 %, Befreiungsgrund, keine Steuer
	inv.SmallBusiness = true
	inv.Recalc()
	x, _ = BuildCII(inv, s)
	e, _ = einvoice.ParseXML(x)
	if len(e.Taxes) != 1 || e.Taxes[0].Category != "E" || e.Taxes[0].RatePct != "0" || e.TaxCents != 0 || e.GrossCents != 83730 {
		t.Errorf("Kleinunternehmer: %+v", e.Taxes)
	}
	if !strings.Contains(string(x), "ExemptionReason>Kein Ausweis von Umsatzsteuer, da Kleinunternehmer gemäß § 19 UStG") {
		t.Error("Befreiungsgrund fehlt")
	}

	// bezahlt: nichts mehr zu zahlen
	inv.PaidAt = "2026-12-10"
	x, _ = BuildCII(inv, s)
	e, _ = einvoice.ParseXML(x)
	if e.PayableCents != 0 || !strings.Contains(string(x), "<ram:TotalPrepaidAmount>837.30</ram:TotalPrepaidAmount>") {
		t.Errorf("bezahlt: zu zahlen %d", e.PayableCents)
	}

	// Storno: Gutschrift 381 mit positiven Beträgen und Verweis auf das Original
	inv, s = sample()
	inv.Kind, inv.CancelsNumber, inv.CancelsDate = "cancellation", "RE-2026-0041", "2026-11-30"
	for i := range inv.Items {
		inv.Items[i].QtyMilli = -inv.Items[i].QtyMilli
	}
	inv.Recalc()
	x, _ = BuildCII(inv, s)
	e, _ = einvoice.ParseXML(x)
	if e.TypeCode != "381" || e.GrossCents != 99042 || e.PayableCents != 0 || !strings.Contains(string(x), "<ram:IssuerAssignedID>RE-2026-0041</ram:IssuerAssignedID>") {
		t.Errorf("Storno: %s %d %d", e.TypeCode, e.GrossCents, e.PayableCents)
	}
}

func TestPricesGrossDocuments(t *testing.T) {
	inv, s := sample()
	inv.PricesGross = true
	inv.Items = []store.Item{{Description: "Abo", QtyMilli: 1000, Unit: "Monat", PriceCents: 11905, RateBP: 1900},
		{Description: "Buch", QtyMilli: 2000, Unit: "Stück", PriceCents: 1070, RateBP: 700}}
	inv.Recalc()
	txt := pdfText(t, inv, s)
	mustContain(t, "Brutto-PDF", txt, "Preis brutto", "Gesamt brutto", "119,05 €", "21,40 €", "Summe netto", "120,04 €",
		"Umsatzsteuer 19 % auf 100,04 €", "19,01 €", "Umsatzsteuer 7 % auf 20,00 €", "1,40 €", "140,45 €", "Alle Preise enthalten")
	x, _ := BuildCII(inv, s)
	for _, want := range []string{"<ram:ChargeAmount>100.0400</ram:ChargeAmount>", "<ram:ChargeAmount>10.0000</ram:ChargeAmount>",
		"<ram:LineTotalAmount>100.04</ram:LineTotalAmount>", "<ram:CalculatedAmount>19.01</ram:CalculatedAmount>",
		"<ram:BasisAmount>100.04</ram:BasisAmount>", "<ram:GrandTotalAmount>140.45</ram:GrandTotalAmount>"} {
		if !strings.Contains(string(x), want) {
			t.Errorf("XML ohne %s", want)
		}
	}
	e, err := einvoice.ParseXML(x)
	if err != nil || e.NetCents != 12004 || e.TaxCents != 2041 || e.GrossCents != 14045 {
		t.Errorf("XML gelesen: %v %+v", err, e)
	}
}
