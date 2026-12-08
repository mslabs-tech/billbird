package web

import (
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

// baseSettingsForm ist ein vollständiges Einstellungsformular mit den gespeicherten Werten.
func baseSettingsForm(set store.Settings) url.Values {
	return url.Values{"company_name": {set.CompanyName}, "street": {set.Street}, "zip": {set.Zip}, "city": {set.City}, "country": {"DE"},
		"tax_number": {set.TaxNumber}, "iban": {set.IBAN}, "bic": {set.BIC}, "invoice_prefix": {set.InvoicePrefix},
		"number_digits": {"4"}, "payment_days": {"14"}, "customer_prefix": {"K-"}}
}

// Inhaltsblöcke über die Einstellungen: nur mit dem Reiter „Gestaltung“ geändert, Pflichtangaben nicht abschaltbar.
func TestSettingsLayoutBlocks(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	set, _ := st.Settings()
	if _, body := c.get("/settings"); !strings.Contains(body, `name="show_footer" value="1" checked`) || !strings.Contains(body, `href="#gestaltung"`) {
		t.Fatal("Reiter Gestaltung bzw. Inhaltsblöcke fehlen")
	}

	// ohne den Reiter (alter Formularstand) bleibt alles sichtbar
	if _, body, _ := c.post("/settings", baseSettingsForm(set)); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Fatalf("speichern: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.HideHeader || s2.HideFooter || s2.HideSenderLine || s2.HideFooterBank || s2.HideGiroCode {
		t.Fatalf("Blöcke ohne Reiter ausgeblendet: %+v", s2)
	}

	// alle drei Stellen für Name und Anschrift aus: abgelehnt
	f := baseSettingsForm(set)
	f.Set("layout", "1")
	f.Set("show_footer_bank", "1")
	if _, body, _ := c.post("/settings", f); !strings.Contains(body, "Name und Anschrift deiner Firma müssen auf jeder Rechnung stehen") {
		t.Errorf("unzulässige Kombination: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.HideFooter {
		t.Error("unzulässige Kombination gespeichert")
	}

	// Fußzeile und GiroCode aus, Rest an
	f.Set("show_header", "1")
	f.Set("show_sender_line", "1")
	if _, body, _ := c.post("/settings", f); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Fatalf("speichern: %s", flashOf(body))
	}
	s2, _ := st.Settings()
	if s2.HideHeader || s2.HideSenderLine || !s2.HideFooter || s2.HideFooterBank || !s2.HideGiroCode {
		t.Errorf("gespeichert: header %v sender %v footer %v bank %v giro %v", s2.HideHeader, s2.HideSenderLine, s2.HideFooter, s2.HideFooterBank, s2.HideGiroCode)
	}
	if _, body := c.get("/settings"); !strings.Contains(body, `name="show_footer" value="1" >`) {
		t.Error("Fußzeile im Formular weiter angehakt")
	}
}
