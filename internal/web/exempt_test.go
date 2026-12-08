package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/auth"
	"billbird/internal/store"
)

// Hinweis auf die Steuerbefreiung über die Oberfläche: Vorgabe in den Einstellungen, Auswahl im Entwurf,
// Pflicht beim Festschreiben, Anzeige auf der Rechnung.
func TestFlowTaxExemption(t *testing.T) {
	st, c := setup(t)
	set, _ := st.Settings()
	login(t, c)
	c.post("/customers", url.Values{"name": {"Patient AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})

	// Einstellungen: unbekannter Code und „anderer Grund“ ohne Text werden abgelehnt
	c.get("/settings")
	sf := url.Values{"company_name": {set.CompanyName}, "street": {set.Street}, "zip": {set.Zip}, "city": {set.City}, "country": {"DE"},
		"tax_number": {set.TaxNumber}, "iban": {set.IBAN}, "bic": {set.BIC}, "invoice_prefix": {set.InvoicePrefix}, "default_tax_rate": {"19"},
		"number_digits": {"4"}, "payment_days": {"14"}, "customer_prefix": {"K-"}, "quote_prefix": {"AN-{JJJJ}-"}, "quote_days": {"30"}}
	for code, note := range map[string]string{"4-99": "", "other": ""} {
		sf.Set("tax_exempt_code", code)
		sf.Set("tax_exempt_note", note)
		if _, body, _ := c.post("/settings", sf); !strings.Contains(body, "Steuerbefreiung:") {
			t.Errorf("%s angenommen: %s", code, flashOf(body))
		}
	}
	sf.Set("tax_exempt_code", "4-14")
	sf.Set("tax_exempt_note", "")
	if _, body, _ := c.post("/settings", sf); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Fatalf("Speichern: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.TaxExemptCode != "4-14" || s2.TaxExemptNote != "Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a UStG." {
		t.Errorf("Vorgabe: %q %q", s2.TaxExemptCode, s2.TaxExemptNote)
	}

	// neuer Entwurf trägt die Vorgabe
	_, body := c.get("/invoices/new?customer=1")
	mustAll(t, "Formular", body, `<option value="4-14" data-text="Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a UStG." selected>`,
		`name="tax_exempt_note" maxlength="300" value="Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a UStG."`)

	form := url.Values{"customer_id": {"1"}, "issue_date": {"2026-12-07"}, "item_desc": {"Behandlung"}, "item_qty": {"1"},
		"item_price": {"80"}, "item_rate": {"0"}, "tax_exempt_code": {""}, "tax_exempt_note": {""}}
	_, _, path := c.post("/invoices", form)
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	if _, body, _ := c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil); !strings.Contains(body, "Hinweis auf die Steuerbefreiung") {
		t.Fatalf("ohne Grund festgeschrieben: %s", flashOf(body))
	}
	form.Set("tax_exempt_code", "4-14")
	c.post(fmt.Sprintf("/invoices/%d", id), form)
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	inv, _ := st.Invoice(id)
	if inv.IsDraft() || inv.GrossCents != 8000 || inv.TaxExemptNote != "Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a UStG." {
		t.Fatalf("Rechnung: %+v", inv)
	}
	_, body = c.get(fmt.Sprintf("/invoices/%d", id))
	mustAll(t, "Anzeige", body, "<dt>Steuerbefreiung</dt><dd>Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a UStG.</dd>")

	// Kleinunternehmer: keine Auswahl im Entwurf
	set, _ = st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	if _, body = c.get("/invoices/new?customer=1"); strings.Contains(body, `name="tax_exempt_code"`) {
		t.Error("Auswahl bei Kleinunternehmer")
	}
}

// API: 0-%-Positionen ohne Vorgabe → Entwurf bleibt, 422; mit Vorgabe → festgeschrieben mit Hinweis.
func TestAPITaxExemption(t *testing.T) {
	st, c := setup(t)
	tok := "erp_" + auth.RandomToken(32)
	st.CreateAPIToken("test", hashToken(tok))
	call := func() (int, string) {
		body := `{"customer":{"name":"API Kunde","street":"Weg 1","zip":"10115","city":"Berlin"},"finalize":true,` +
			`"items":[{"description":"Kurs","quantity":1,"unit_price_cents":12000,"tax_rate":0}]}`
		req, _ := http.NewRequest("POST", c.base+"/api/v1/invoices", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b)
	}
	if code, body := call(); code != 422 || !strings.Contains(body, "Steuerbefreiung") {
		t.Fatalf("ohne Vorgabe: %d %s", code, body)
	}
	set, _ := st.Settings()
	set.TaxExemptCode, set.TaxExemptNote = "4-21", "Steuerfreie Bildungsleistung nach § 4 Nr. 21 UStG."
	st.SaveSettings(set)
	if code, body := call(); code != 201 {
		t.Fatalf("mit Vorgabe: %d %s", code, body)
	}
	l, _ := st.Invoices(store.InvoiceFilter{Status: "open"})
	if len(l) != 1 || l[0].TaxExemptNote != set.TaxExemptNote || l[0].GrossCents != 12000 {
		t.Errorf("Rechnung: %+v", l)
	}
}
