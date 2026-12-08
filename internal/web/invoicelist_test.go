package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"billbird/internal/store"
)

// Rechnungsliste: Suche, Filter, Reiter behalten den Filter, Summen ohne Entwürfe, CSV mit Filter.
func TestFlowInvoiceList(t *testing.T) {
	st, c := setup(t)
	render := func(inv *store.Invoice, _ store.Settings) ([]byte, []byte, error) {
		return []byte("%PDF"), []byte("<xml/>"), nil
	}
	alpha := &store.Customer{Name: "Alpha GmbH", Street: "Weg 1", Zip: "10115", City: "Berlin"}
	beta := &store.Customer{Name: "Beta AG", Street: "Weg 2", Zip: "10115", City: "Berlin"}
	st.CreateCustomer(alpha)
	st.CreateCustomer(beta)
	mk := func(cu *store.Customer, date, desc string, price int64) *store.Invoice {
		inv := &store.Invoice{CustomerID: cu.ID, IssueDate: date, Items: []store.Item{{Description: desc, QtyMilli: 1000, PriceCents: price, RateBP: 1900}}}
		inv.ApplyCustomer(cu)
		st.CreateDraft(inv)
		if date == "" {
			return inv
		}
		fin, err := st.Finalize(inv.ID, render)
		if err != nil {
			t.Fatal(err)
		}
		return fin
	}
	mk(alpha, "2026-11-10", "Konzeption", 26807)  // 319,00 brutto, offen
	b := mk(beta, "2026-12-01", "Wartung", 10000) // 119,00 brutto
	mk(alpha, "2026-12-03", "Hosting", 5000)      // 59,50 brutto, offen
	mk(alpha, "", "Entwurf", 99900)               // Entwurf: nicht in der Summe
	if _, err := st.AddPayment(b.ID, "2026-12-05", 11900, 0, "manual", ""); err != nil {
		t.Fatal(err)
	}
	login(t, c)

	_, body := c.get("/invoices")
	// 319,00 + 119,00 + 59,50 = 497,50; offen 319,00 + 59,50 = 378,50
	mustAll(t, "alle", body, "Summe (3 Rechnungen, ohne Entwürfe)", "497,50 €", "davon offen 378,50 €", "Entwurf #4")

	_, body = c.get("/invoices?q=alpha&status=open")
	mustAll(t, "Filter", body, "RE-2026-0001", "RE-2026-0003", "Summe (2 Rechnungen)", "378,50 €", `value="alpha"`,
		`href="/invoices?q=alpha&amp;status=paid"`, `href="/invoices/export.csv?q=alpha&amp;status=open"`, "Filter zurücksetzen",
		`<input type="hidden" name="status" value="open">`)
	if strings.Contains(body, "RE-2026-0002") || strings.Contains(body, "Entwurf #4") {
		t.Error("Filter zeigt fremde Rechnung")
	}
	_, body = c.get("/invoices?von=2026-12-01&bis=2026-12-31&kunde=1")
	if !strings.Contains(body, "RE-2026-0003") || strings.Contains(body, "RE-2026-0001") || strings.Contains(body, "RE-2026-0002") {
		t.Error("Zeitraum/Kunde")
	}
	_, body = c.get("/invoices?q=119,00")
	if !strings.Contains(body, "RE-2026-0002") || strings.Contains(body, "RE-2026-0001") {
		t.Error("Betragssuche")
	}
	_, body = c.get("/invoices?q=gibtsnicht")
	mustAll(t, "leer", body, "Keine Rechnungen zu diesem Filter.")
	// ungültige Werte werden ignoriert und genannt
	_, body = c.get("/invoices?jahr=20x6&von=gestern&kunde=-1&status=weg")
	mustAll(t, "ungültig", body, "Nicht berücksichtigt (ungültig): Status, Jahr, Datum von, Kunde.", "RE-2026-0001", "RE-2026-0002")
	// Script im Suchbegriff wird maskiert
	_, body = c.get("/invoices?q=%3Cscript%3E")
	if strings.Contains(body, "<script>") {
		t.Error("Suchbegriff nicht maskiert")
	}

	// CSV mit demselben Filter, ohne Entwürfe
	_, csv := c.get("/invoices/export.csv?q=alpha&status=open")
	if !strings.Contains(csv, "RE-2026-0001") || !strings.Contains(csv, "RE-2026-0003") || strings.Contains(csv, "RE-2026-0002") || strings.Contains(csv, "Entwurf") {
		t.Errorf("CSV:\n%s", csv)
	}

	// ohne Anmeldung keine Liste
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	for _, p := range []string{"/invoices?q=alpha", "/invoices/export.csv?q=alpha"} {
		resp, err := anon.Get(c.base + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Request.URL.Path != "/login" || strings.Contains(string(b), "RE-2026") {
			t.Errorf("%s ohne Anmeldung", p)
		}
	}
}
