package invoice

import (
	"bytes"
	"strings"
	"testing"

	"billbird/internal/money"
	"billbird/internal/store"
)

func dunningText(t *testing.T, d *store.Dunning, inv *store.Invoice, s store.Settings) string {
	t.Helper()
	var b strings.Builder
	pdf, err := renderDunning(d, inv, s, func(x string) { b.WriteString(x + "\n") })
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal("kein PDF")
	}
	return b.String()
}

// 2. Mahnung zu einer teilweise bezahlten Rechnung: 356,96 brutto, 100,00 gezahlt → 256,96 offen;
// frühere Gebühr 2,50 + diese 5,00 → zu zahlen 264,46.
func TestDunningPDF(t *testing.T) {
	inv, s := sample()
	inv.Number, inv.IssueDate, inv.DueDate, inv.GrossCents = "RE-2026-0007", "2026-03-01", "2026-03-15", 35696
	d := &store.Dunning{Level: 2, IssueDate: "2026-04-20", DueDate: "2026-04-27", OpenCents: 25696, FeeCents: 500, FeesBeforeCents: 250,
		Text: "Bitte zahlen Sie.", CreatedAt: "2026-04-20T08:00:00Z"}
	txt := dunningText(t, d, inv, s)
	mustContain(t, "Mahnung", txt, "2. Mahnung zur Rechnung RE-2026-0007", "20.04.2026", "Zahlbar bis", "27.04.2026",
		"Rechnung RE-2026-0007 vom 01.03.2026", "356,96 €", "bereits gezahlt", "-100,00 €",
		"Mahngebühren aus früheren Schreiben", "2,50 €", "Mahngebühr 2. Mahnung", "5,00 €", "264,46 €",
		"Bitte zahlen Sie.", "keine Umsatzsteuer", s.CompanyName, s.IBAN)

	// Erinnerung ohne Gebühren und ohne Teilzahlung: kein Hinweis auf Gebühren
	d = &store.Dunning{Level: 0, IssueDate: "2026-03-20", DueDate: "2026-03-27", OpenCents: 35696, Text: "Erinnerung", CreatedAt: "2026-03-20T08:00:00Z"}
	txt = dunningText(t, d, inv, s)
	mustContain(t, "Erinnerung", txt, "Zahlungserinnerung zur Rechnung RE-2026-0007", "356,96 €")
	for _, no := range []string{"bereits gezahlt", "Mahngebühr", "Umsatzsteuer"} {
		if strings.Contains(txt, no) {
			t.Errorf("Erinnerung enthält %q", no)
		}
	}
}

// Angebot: Titel, Gültigkeit, kein GiroCode-Hinweis, Kleinunternehmer-Hinweis; PDF/A ohne Anhang.
func TestQuotePDF(t *testing.T) {
	inv, s := sample()
	s.SmallBusiness = true
	q := &store.Quote{Invoice: *inv, ValidUntil: "2027-01-06"}
	q.Kind, q.Number, q.IssueDate, q.DueDate, q.ServiceFrom, q.ServiceTo = "quote", "AN-2026-0003", "2026-12-07", "2027-01-06", "", ""
	q.SmallBusiness, q.Closing = true, "Gültig bis {gueltig}, Angebot {nummer} über {betrag}."
	q.Recalc()
	txt := pdfText(t, &q.Invoice, s)
	mustContain(t, "Angebot", txt, "Angebot Nr.", "AN-2026-0003", "Gültig bis", "06.01.2027", "Gemäß § 19 UStG",
		"Gültig bis 06.01.2027, Angebot AN-2026-0003 über "+money.EUR(q.GrossCents)+".")
	for _, no := range []string{"GiroCode", "Rechnung Nr.", "Leistungsdatum", "entspricht Rechnungsdatum"} {
		if strings.Contains(txt, no) {
			t.Errorf("Angebot enthält %q", no)
		}
	}
	q.FinalizedAt = "2026-12-07T09:00:00Z"
	pdf, err := RenderQuote(q, s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdf, []byte("<pdfaid:part>3</pdfaid:part>")) || bytes.Contains(pdf, []byte("/EmbeddedFile")) {
		t.Error("Angebot kein PDF/A-3 ohne Anhang")
	}
}
