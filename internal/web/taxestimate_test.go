package web

import (
	"net/url"
	"strings"
	"testing"
)

// Steuerschätzung über die Oberfläche für ein abgeschlossenes Jahr (2025, Grundtarif):
// Gewinn 59.500 € (Regelbesteuerung, USt ist Betriebseinnahme), Abzüge 7.500 € → zvE 52.000 €;
// ESt 11.407 € (nachgerechnet aus § 32a EStG 2025), Soli 0 (unter der Freigrenze),
// KiSt 9 % = 1.026,63 €, zusammen 12.433,63 €; Vorauszahlungen 2.000 € → Rücklage 10.433,63 €.
func TestTaxEstimate(t *testing.T) {
	st, c := setup(t)
	if _, _, path := c.getPath("/reports/steuer"); path != "/login" {
		t.Errorf("ohne Login: %s", path)
	}
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.get("/invoices/new")
	c.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {"2025-06-02"}, "item_desc": {"Projekt"}, "item_qty": {"1"},
		"item_price": {"50000"}, "item_rate": {"19"}})
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	if _, err := st.AddPayment(1, "2025-06-30", 5_950_000, 0, "manual", ""); err != nil {
		t.Fatal(err)
	}

	_, body := c.get("/reports/steuer?jahr=2025")
	for _, want := range []string{"Steuerschätzung 2025", "keine Steuerberatung", "59.500,00 €", "Grundtarif 2025", "Umsatzsteuer (Zahllast getrennt"} {
		if !strings.Contains(body, want) {
			t.Errorf("fehlt: %q", want)
		}
	}
	// ungültige Eingaben: nicht gespeichert, Eingabe bleibt stehen
	_, body, _ = c.post("/reports/steuer", url.Values{"jahr": {"2025"}, "deductions": {"abc"}, "church": {"9"}})
	if !strings.Contains(body, "ungültiger Betrag") {
		t.Errorf("Validierung: %s", flashOf(body))
	}
	if p, _ := st.TaxProfile(2025); p.Saved {
		t.Fatal("ungültige Angaben gespeichert")
	}
	if code, _, _ := c.post("/reports/steuer", url.Values{"csrf": {"falsch"}, "jahr": {"2025"}}); code != 403 {
		t.Errorf("falsches CSRF: %d", code)
	}

	c.get("/reports/steuer?jahr=2025")
	_, body, _ = c.post("/reports/steuer", url.Values{"jahr": {"2025"}, "deductions": {"7.500,00"}, "church": {"9"}, "prepaid": {"2000"}})
	for _, want := range []string{"Angaben gespeichert", "52.000,00 €", "11.407,00 €", "1.026,63 €", "12.433,63 €", "Ø 23,91 %", "10.433,63 €", "Nachzahlung"} {
		if !strings.Contains(body, want) {
			t.Errorf("fehlt nach Speichern: %q", want)
		}
	}
	if p, _ := st.TaxProfile(2025); !p.Saved || p.Deductions != 750_000 || p.ChurchBP != 900 || p.Prepaid != 200_000 || p.Joint {
		t.Errorf("gespeichert: %+v", p)
	}

	// Splitting: 2 × ESt(26.000 €) = 6.390 €
	c.post("/reports/steuer", url.Values{"jahr": {"2025"}, "joint": {"1"}, "deductions": {"7500"}})
	if _, body = c.get("/reports/steuer?jahr=2025"); !strings.Contains(body, "Splittingtarif 2025") || !strings.Contains(body, "6.390,00 €") {
		t.Error("Splitting")
	}
	// Jahr aus der Zukunft oder Unsinn → laufendes Jahr
	if _, body = c.get("/reports/steuer?jahr=2999"); strings.Contains(body, "Steuerschätzung 2999") {
		t.Error("Zukunftsjahr angenommen")
	}
	// Jahr ohne hinterlegten Tarif: deutlicher Hinweis
	if _, body = c.get("/reports/steuer?jahr=2024"); !strings.Contains(body, "Für 2024 ist kein Einkommensteuertarif hinterlegt") {
		t.Error("Tarif-Hinweis fehlt")
	}
	if _, body = c.get("/reports"); !strings.Contains(body, `href="/reports/steuer"`) {
		t.Error("Link in den Auswertungen fehlt")
	}
}
