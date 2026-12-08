package web

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

// Skonto über die Oberfläche: Vorgabe in den Einstellungen, Rechnung, automatische Buchung beim Bankabgleich
// (rechtzeitig) und Ausbuchen von Hand (verspätet). Werte: 268,07 + 19 % = 319,00; 2 % = 6,38; zu zahlen 312,62.
func TestFlowSkonto(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	set, _ := st.Settings()
	c.get("/settings")
	sf := url.Values{"company_name": {set.CompanyName}, "street": {set.Street}, "zip": {set.Zip}, "city": {set.City}, "country": {"DE"},
		"tax_number": {set.TaxNumber}, "iban": {set.IBAN}, "bic": {set.BIC}, "invoice_prefix": {set.InvoicePrefix},
		"number_digits": {"4"}, "payment_days": {"14"}, "customer_prefix": {"K-"}}
	for name, v := range map[string][2]string{
		"nur Prozent":      {"2", ""},
		"nur Tage":         {"", "7"},
		"länger als Ziel":  {"2", "20"},
		"100 %":            {"100", "7"},
		"zu viele Stellen": {"2,125", "7"},
	} {
		sf.Set("skonto", v[0])
		sf.Set("skonto_days", v[1])
		if _, body, _ := c.post("/settings", sf); !strings.Contains(flashOf(body), "Skonto") {
			t.Errorf("%s: %s", name, flashOf(body))
		}
	}
	sf.Set("skonto", "2")
	sf.Set("skonto_days", "7")
	if _, body, _ := c.post("/settings", sf); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Fatalf("Einstellungen: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.SkontoBP != 200 || s2.SkontoDays != 7 {
		t.Fatalf("gespeichert: %d %d", s2.SkontoBP, s2.SkontoDays)
	}

	c.post("/customers", url.Values{"name": {"Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	_, body := c.get("/invoices/new")
	if !strings.Contains(body, `name="skonto" inputmode="decimal" placeholder="–" value="2"`) || !strings.Contains(body, `name="skonto_days" type="number" min="0" max="365" value="7"`) {
		t.Fatal("Vorgabe nicht im Formular")
	}
	newInvoice := func(issue string) *store.Invoice {
		t.Helper()
		_, _, path := c.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {issue}, "item_desc": {"Beratung"}, "item_qty": {"1"},
			"item_price": {"268,07"}, "item_rate": {"19"}, "skonto": {"2"}, "skonto_days": {"7"}})
		var id int64
		fmt.Sscanf(path, "/invoices/%d", &id)
		c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
		inv, err := st.Invoice(id)
		if err != nil || inv.Number == "" || inv.SkontoCents() != 638 {
			t.Fatalf("Rechnung %s: %v %+v", path, err, inv)
		}
		return inv
	}

	// rechtzeitig gezahlt: Bankabgleich bucht das Skonto automatisch
	a := newInvoice("2026-12-07")
	_, body = c.get(fmt.Sprintf("/invoices/%d", a.ID))
	if !strings.Contains(body, "2 % bis 14.12.2026: 6,38 € – zu zahlen 312,62 €") {
		t.Error("Skonto nicht auf der Rechnungsseite")
	}
	importTx(t, st, "2026-12-12", 31262, "Kunde", "DE89370400440532013000", "Rechnung "+a.Number+" abzgl. Skonto")
	c.post("/bank/process", nil)
	a, _ = st.Invoice(a.ID)
	if a.Status != "paid" || a.PaidAt != "2026-12-12" || a.SkontoTakenCents != 638 {
		t.Errorf("automatisch: %s %s %d", a.Status, a.PaidAt, a.SkontoTakenCents)
	}
	_, body = c.get(fmt.Sprintf("/invoices/%d", a.ID))
	if !strings.Contains(body, "Skonto abgezogen: <strong>6,38 €</strong> (davon netto 5,36 €, USt. 1,02 €) zum 12.12.2026 · automatisch beim Bankabgleich") {
		t.Error("Abzug nicht angezeigt")
	}

	// verspätet gezahlt: keine automatische Buchung, Ausbuchen von Hand mit Hinweis
	b := newInvoice("2026-12-07")
	importTx(t, st, "2026-12-16", 31262, "Kunde", "DE89370400440532013000", "Rechnung "+b.Number)
	c.post("/bank/process", nil)
	b, _ = st.Invoice(b.ID)
	if b.Status != "open" || b.OpenCents() != 638 {
		t.Fatalf("verspätet: %s %d", b.Status, b.OpenCents())
	}
	_, body = c.get(fmt.Sprintf("/invoices/%d", b.ID))
	if !strings.Contains(body, "Rest als Skonto ausbuchen") || !strings.Contains(body, "nach Ablauf der Skontofrist (14.12.2026)") {
		t.Error("Hinweis auf verspätetes Skonto fehlt")
	}

	// Sicherheit
	if code, _, _ := c.post(fmt.Sprintf("/invoices/%d/skonto", b.ID), url.Values{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	resp, _ := anon.PostForm(c.base+fmt.Sprintf("/invoices/%d/skonto", b.ID), url.Values{})
	resp.Body.Close()
	if got, _ := st.Invoice(b.ID); got.Status != "open" {
		t.Fatal("ohne Anmeldung ausgebucht")
	}

	c.get(fmt.Sprintf("/invoices/%d", b.ID))
	_, body, _ = c.post(fmt.Sprintf("/invoices/%d/skonto", b.ID), nil)
	if b, _ = st.Invoice(b.ID); b.Status != "paid" || !strings.Contains(body, "Skonto über 6,38 € abgezogen") {
		t.Errorf("von Hand: %s %s", b.Status, flashOf(body))
	}
	_, body, _ = c.post(fmt.Sprintf("/invoices/%d/skonto/delete", b.ID), nil)
	if b, _ = st.Invoice(b.ID); b.Status != "open" || b.OpenCents() != 638 || !strings.Contains(body, "wieder offen") {
		t.Errorf("zurückgenommen: %s %s", b.Status, flashOf(body))
	}
	// ohne passenden Rest: abgelehnt
	c.post(fmt.Sprintf("/invoices/%d/paid", b.ID), url.Values{"paid": {"1"}, "paid_at": {"2026-12-16"}})
	_, body, _ = c.post(fmt.Sprintf("/invoices/%d/skonto", b.ID), nil)
	if !strings.Contains(flashOf(body), "nicht offen") {
		t.Errorf("bezahlt ausgebucht: %s", flashOf(body))
	}
}
