package invoice

import (
	"strings"
	"testing"

	"billbird/internal/store"
)

// Inhaltsblöcke ein-/ausblenden; Pflichtangaben (Name, Anschrift, Steuernummer) bleiben in jeder Kombination.
func TestLayoutBlocks(t *testing.T) {
	inv, s := sample()
	s.Register = "Amtsgericht Musterstadt, HRB 999"
	inv.PaidAt = ""
	gone := func(what, txt string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if strings.Contains(txt, p) {
				t.Errorf("%s: %q steht noch da", what, p)
			}
		}
	}

	txt := pdfText(t, inv, s)
	mustContain(t, "Standard", txt, "IBAN DE02120300000000202051", "BIC BYLADEM1001", "Tel. 0123 456789", "Steuernr. 123/456/78901",
		"Muster Wetterdienst · Hauptstraße 1 · 12345 Musterstadt", "GiroCode: mit der Banking-App")

	b := s
	b.HideFooterBank = true
	txt = pdfText(t, inv, b)
	gone("ohne Bankdaten", txt, "IBAN DE02", "BIC BYLADEM1001")
	mustContain(t, "ohne Bankdaten", txt, "Tel. 0123 456789", "Steuernr. 123/456/78901")

	f := s
	f.HideFooter = true
	txt = pdfText(t, inv, f)
	gone("ohne Fußzeile", txt, "IBAN DE02", "Tel. 0123 456789")
	mustContain(t, "ohne Fußzeile: Pflichtangaben als Zeile", txt,
		"Steuernr. 123/456/78901 · USt-IdNr. DE123456789 · Amtsgericht Musterstadt, HRB 999", "Seite 1 von {nb}")

	h := s
	h.HideHeader, h.HideSenderLine = true, true
	txt = pdfText(t, inv, h)
	gone("ohne Briefkopf und Absenderzeile", txt, "Muster Wetterdienst · Hauptstraße 1")
	mustContain(t, "Name und Anschrift aus der Fußzeile", txt, "Muster Wetterdienst\n", "Hauptstraße 1\n12345 Musterstadt")

	g := s
	g.HideGiroCode = true
	gone("ohne GiroCode", pdfText(t, inv, g), "GiroCode: mit der Banking-App")

	all := s
	all.HideHeader, all.HideSenderLine, all.HideFooter = true, true, true
	if all.LayoutError() == "" {
		t.Error("Briefkopf, Absenderzeile und Fußzeile zugleich abschaltbar")
	}
	for _, ok := range []store.Settings{s, b, f, h, g} {
		if ok.LayoutError() != "" {
			t.Errorf("zulässige Kombination abgelehnt: %+v", ok.LayoutError())
		}
	}
}

// Eigene Kundenfelder stehen im Infoblock von Rechnung und Mahnung.
func TestDocFieldsInInfoBlock(t *testing.T) {
	inv, s := sample()
	inv.CustFields = `[{"l":"Projekt","v":"Relaunch"},{"l":"Bestellnr.","v":"PO-4711"}]`
	txt := pdfText(t, inv, s)
	mustContain(t, "Rechnung", txt, "Projekt\nRelaunch\n", "Bestellnr.\nPO-4711\n")
	d := &store.Dunning{Level: 1, IssueDate: "2027-01-10", DueDate: "2027-01-17", OpenCents: inv.GrossCents, CreatedAt: "2027-01-10T09:00:00+01:00"}
	var b strings.Builder
	if _, err := renderDunning(d, inv, s, func(x string) { b.WriteString(x + "\n") }); err != nil {
		t.Fatal(err)
	}
	mustContain(t, "Mahnung", b.String(), "Bestellnr.\nPO-4711\n")
	inv.CustFields = ""
	if strings.Contains(pdfText(t, inv, s), "PO-4711") {
		t.Error("Felder ohne Schnappschuss")
	}
}
