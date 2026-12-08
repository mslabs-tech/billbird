package invoice

import (
	"os"
	"strings"
	"testing"

	"billbird/internal/einvoice"
	"billbird/internal/store"
)

// Abschlagsrechnung: Titel, Typ 326, kein unterstelltes Leistungsdatum.
func TestDepositDocument(t *testing.T) {
	_, s := sample()
	inv := &store.Invoice{Number: "RE-2026-0050", Kind: "invoice", DocType: "deposit", IssueDate: "2026-03-10", DueDate: "2026-03-24",
		CustName: "Bauherr GmbH", CustStreet: "Weg 1", CustZip: "54321", CustCity: "Köln", CustCountry: "DE", Currency: "EUR",
		Items: []store.Item{{Description: "Abschlag 30 % auf Angebot AN-2026-0003 vom 02.03.2026", QtyMilli: 1000, PriceCents: 300_000, RateBP: 1900}}}
	inv.Recalc()
	txt := pdfText(t, inv, s)
	mustContain(t, "Abschlag", txt, "Abschlagsrechnung Nr.", "RE-2026-0050", "Anzahlung", "3.570,00 €")
	if strings.Contains(txt, "Leistungsdatum") {
		t.Error("Leistungsdatum auf der Abschlagsrechnung")
	}
	inv.ServiceFrom, inv.ServiceTo = "2026-04-01", "2026-05-31"
	mustContain(t, "geplanter Zeitraum", pdfText(t, inv, s), "Leistung voraussichtl.", "01.04.2026 – 31.05.2026")
	x, err := BuildCII(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	e, err := einvoice.ParseXML(x)
	if err != nil {
		t.Fatal(err)
	}
	if e.TypeCode != "326" || e.CreditNote || e.GrossCents != 357_000 || e.PayableCents != 357_000 {
		t.Errorf("XML: %s %v %d %d", e.TypeCode, e.CreditNote, e.GrossCents, e.PayableCents)
	}
}

// Schlussrechnung: Abzugspositionen negativ, Aufstellung mit Netto/USt/Brutto der Abschläge.
func TestFinalDocument(t *testing.T) {
	_, s := sample()
	inv := &store.Invoice{Number: "RE-2026-0060", Kind: "invoice", DocType: "final", IssueDate: "2026-06-01", ServiceFrom: "2026-03-01", ServiceTo: "2026-05-29",
		CustName: "Bauherr GmbH", CustStreet: "Weg 1", CustZip: "54321", CustCity: "Köln", CustCountry: "DE", Currency: "EUR", DueDate: "2026-06-15",
		Items: []store.Item{
			{Description: "Trockenbau", QtyMilli: 1000, PriceCents: 1_000_000, RateBP: 1900},
			{Description: "Fachbuch", QtyMilli: 1000, PriceCents: 100_000, RateBP: 700},
			{Description: "Abzüglich Abschlagsrechnung RE-2026-0050 vom 10.03.2026 (Anteil 19 % USt.)", QtyMilli: 1000, PriceCents: -300_000, RateBP: 1900, DepositID: 5},
			{Description: "Abzüglich Abschlagsrechnung RE-2026-0050 vom 10.03.2026 (Anteil 7 % USt.)", QtyMilli: 1000, PriceCents: -30_000, RateBP: 700, DepositID: 5},
		},
		Deposits: []store.DepositRef{{ID: 5, Number: "RE-2026-0050", IssueDate: "2026-03-10", NetCents: 330_000, TaxCents: 59_100, GrossCents: 389_100}},
	}
	inv.Recalc()
	// Rest: 7.000,00 @19 % (1.330,00) + 700,00 @7 % (49,00) = 9.079,00
	if inv.NetCents != 770_000 || inv.TaxCents != 137_900 || inv.GrossCents != 907_900 {
		t.Fatalf("Summen: %d/%d/%d", inv.NetCents, inv.TaxCents, inv.GrossCents)
	}
	txt := pdfText(t, inv, s)
	mustContain(t, "Aufstellung", txt, "Schlussrechnung Nr.", "Aufstellung der Abschläge", "Gesamte Leistung",
		"11.000,00 €", "1.970,00 €", "12.970,00 €", // gesamt
		"abzgl. Abschlagsrechnung RE-2026-0050 vom 10.03.2026", "-3.300,00 €", "-591,00 €", "-3.891,00 €",
		"Verbleibender Betrag dieser Rechnung", "7.700,00 €", "1.379,00 €", "9.079,00 €")
	x, err := BuildCII(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	e, err := einvoice.ParseXML(x)
	if err != nil {
		t.Fatal(err)
	}
	if e.TypeCode != "380" || e.NetCents != 770_000 || e.TaxCents != 137_900 || e.PayableCents != 907_900 || len(e.Lines) != 4 ||
		e.Lines[2].NetCents != -300_000 {
		t.Errorf("XML: %s %d %d %d %+v", e.TypeCode, e.NetCents, e.TaxCents, e.PayableCents, e.Lines)
	}
	if len(e.Taxes) != 2 || e.Taxes[0].BaseCents != 700_000 || e.Taxes[0].TaxCents != 133_000 || e.Taxes[1].BaseCents != 70_000 || e.Taxes[1].TaxCents != 4_900 {
		t.Errorf("Steuern: %+v", e.Taxes)
	}
	if p := os.Getenv("ERP_SAMPLE_DIR"); p != "" {
		pdf, _, err := Render(inv, s)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(p+"/final.pdf", pdf, 0o644)
	}
	// Kleinunternehmer: nur Beträge
	inv.SmallBusiness = true
	inv.Deposits[0].NetCents, inv.Deposits[0].TaxCents, inv.Deposits[0].GrossCents = 330_000, 0, 330_000
	inv.Recalc()
	txt = pdfText(t, inv, s)
	mustContain(t, "Kleinunternehmer", txt, "Gesamte Leistung", "11.000,00 €", "-3.300,00 €", "7.700,00 €")
	if strings.Contains(txt, "USt.\n") {
		t.Error("USt.-Spalte beim Kleinunternehmer")
	}
}
