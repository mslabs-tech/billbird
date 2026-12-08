package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"billbird/internal/auth"
	"billbird/internal/store"
)

// Rabatte über die Formulare: Rechnung, Angebot, Vorlage. Werte von Hand:
// 3 × 99,99 = 299,97 − 10 % (30,00) = 269,97; 5 % auf alles = 13,4985 → 13,50; netto 256,47;
// 19 % = 48,7293 → 48,73; brutto 305,20.
func TestFlowDiscount(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	form := url.Values{"customer_id": {"1"}, "item_desc": {"Konzeption"}, "item_qty": {"3"}, "item_unit": {"Std."},
		"item_price": {"99,99"}, "item_rate": {"19"}, "item_disc": {"10"}, "discount": {"5 %"}}

	_, body := c.get("/invoices/new")
	if !strings.Contains(body, `name="item_disc"`) || !strings.Contains(body, `name="discount"`) || !strings.Contains(body, "Rabatt %</th>") {
		t.Fatal("Rabattfelder fehlen")
	}
	for name, v := range map[string][2]string{
		"Position > 100":   {"item_disc", "100,01"},
		"Position negativ": {"item_disc", "-5"},
		"Position Text":    {"item_disc", "viel"},
		"Gesamt zu genau":  {"discount", "2,125"},
		"Gesamt > 100":     {"discount", "150"},
	} {
		bad := url.Values{}
		for k, vs := range form {
			bad[k] = vs
		}
		bad.Set(v[0], v[1])
		if _, body, _ := c.post("/invoices", bad); !strings.Contains(flashOf(body), "zwischen 0 und 100") {
			t.Errorf("%s angenommen: %s", name, flashOf(body))
		}
	}
	if l, _ := st.Invoices(store.InvoiceFilter{}); len(l) != 0 {
		t.Fatalf("ungültige Rechnung gespeichert")
	}
	_, body, path := c.post("/invoices", form)
	inv, err := st.Invoice(1)
	if path != "/invoices/1" || err != nil || inv.DiscountBP != 500 || inv.Items[0].DiscountBP != 1000 || inv.GrossCents != 30520 {
		t.Fatalf("Rechnung %s: %v %+v", path, err, inv)
	}
	// Entwurf zeigt die Werte wieder im Formular
	if !strings.Contains(body, `title="Rabatt auf diese Position in %" value="10"`) || !strings.Contains(body, `id="discount" class="disc-total" inputmode="decimal" placeholder="–" value="5"`) {
		t.Error("Entwurf ohne Rabattwerte")
	}
	// festgeschrieben: Rabattspalte und Zwischensumme auf der Rechnungsseite
	_, body, _ = c.post("/invoices/1/finalize", nil)
	mustAll(t, "Rechnungsseite", body, "<th class=\"num\">Rabatt</th>", "10 %", "269,97 €", "Zwischensumme", "abzgl. 5 % Rabatt",
		"13,50 €", "256,47 €", "305,20 €")
	// Kopie übernimmt die Rabatte
	c.get("/invoices/1")
	c.post("/invoices/1/copy", nil)
	if cp, err := st.Invoice(2); err != nil || cp.DiscountBP != 500 || cp.Items[0].DiscountBP != 1000 {
		t.Errorf("Kopie: %v %+v", err, cp)
	}

	// Angebot
	c.get("/quotes/new")
	qf := url.Values{"issue_date": {"2026-12-07"}}
	for k, v := range form {
		qf[k] = v
	}
	c.post("/quotes", qf)
	if q, err := st.Quote(1); err != nil || q.DiscountBP != 500 || q.GrossCents != 30520 {
		t.Errorf("Angebot: %v %+v", err, q)
	}

	// Vorlage → erzeugte Rechnung mit Rabatten
	first := time.Now().In(store.Loc)
	first = time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, store.Loc)
	c.get("/recurring/new")
	rf := url.Values{"name": {"Wartung"}, "interval_months": {"1"}, "next_date": {first.Format("2006-01-02")}, "period": {"none"}, "active": {"1"}}
	for k, v := range form {
		rf[k] = v
	}
	if _, body, path := c.post("/recurring", rf); path != "/recurring" {
		t.Fatalf("Vorlage: %s", flashOf(body))
	}
	_, body = c.get("/recurring/1")
	if !strings.Contains(body, `value="5"`) || !strings.Contains(body, "305,20 €") {
		t.Error("Vorlage ohne Rabatt")
	}
	c.post("/recurring/run", nil)
	list, _ := st.Invoices(store.InvoiceFilter{})
	var gen *store.Invoice
	for _, i := range list {
		if i.RecurringID == 1 {
			gen, _ = st.Invoice(i.ID)
		}
	}
	if gen == nil || gen.DiscountBP != 500 || gen.Items[0].DiscountBP != 1000 || gen.GrossCents != 30520 {
		t.Errorf("erzeugte Rechnung: %+v", gen)
	}
}

func mustAll(t *testing.T, what, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("%s ohne %q", what, p)
		}
	}
}

// API: Rabatte je Position und auf die Gesamtsumme (Werte wie in TestFlowDiscount).
func TestAPIDiscount(t *testing.T) {
	st, c := setup(t)
	tok := "erp_" + auth.RandomToken(32)
	st.CreateAPIToken("test", hashToken(tok))
	for _, d := range []string{"-1", "100.01", "2.125", "\"viel\""} {
		bad := `{"customer":{"name":"API Kunde"},"discount":` + d + `,"items":[{"description":"x","quantity":1,"unit_price_cents":100}]}`
		req, _ := http.NewRequest("POST", c.base+"/api/v1/invoices", strings.NewReader(bad))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Errorf("Gesamtrabatt %s: %d %s", d, resp.StatusCode, b)
		}
	}
	if l, _ := st.Invoices(store.InvoiceFilter{}); len(l) != 0 {
		t.Fatal("ungültige Rechnung angelegt")
	}
	body := `{"customer":{"name":"API Kunde"},"discount":5,"items":[{"description":"Konzeption","quantity":3,"unit_price_cents":9999,"tax_rate":19,"discount":10}]}`
	req, _ := http.NewRequest("POST", c.base+"/api/v1/invoices", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var out map[string]any
	json.Unmarshal(b, &out)
	if resp.StatusCode != 201 || out["net_cents"].(float64) != 25647 || out["tax_cents"].(float64) != 4873 || out["gross_cents"].(float64) != 30520 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if inv, _ := st.Invoice(int64(out["id"].(float64))); inv.DiscountBP != 500 || inv.Items[0].DiscountBP != 1000 {
		t.Errorf("gespeichert: %+v", inv)
	}
}
