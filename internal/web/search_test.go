package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"billbird/internal/store"
)

// Schnellsuche: Suchfeld auf jeder Seite, Ergebnisse je Bereich, Direktsprung bei eindeutiger Nummer,
// Eingabeprüfung, Maskierung, nur mit Anmeldung.
func TestFlowSearch(t *testing.T) {
	st, c := setup(t)
	render := func(inv *store.Invoice, _ store.Settings) ([]byte, []byte, error) {
		return []byte("%PDF"), []byte("<xml/>"), nil
	}
	alpha := &store.Customer{Name: "Alpha <b>GmbH</b>", Street: "Weg 1", Zip: "10115", City: "Berlin"}
	st.CreateCustomer(alpha)
	for _, date := range []string{"2026-11-10", "2026-11-11"} {
		inv := &store.Invoice{CustomerID: alpha.ID, IssueDate: date, Items: []store.Item{{Description: "Konzeption", QtyMilli: 1000, PriceCents: 26807, RateBP: 1900}}}
		inv.ApplyCustomer(alpha)
		st.CreateDraft(inv)
		if _, err := st.Finalize(inv.ID, render); err != nil {
			t.Fatal(err)
		}
	}
	st.SaveArticle(&store.Article{Number: "A-100", Name: "Konzeption Stunde", PriceCents: 8000, RateBP: 1900})
	login(t, c)

	_, body := c.get("/")
	mustAll(t, "Suchfeld", body, `<form class="quicksearch" method="get" action="/search" role="search">`)

	_, body = c.get("/search?q=konzeption")
	mustAll(t, "Treffer", body, "<h2>Rechnungen</h2>", "RE-2026-0001", "RE-2026-0002", "<h2>Artikel</h2>", "A-100",
		`value="konzeption"`, "319,00 €")
	if strings.Contains(body, "<h2>Kunden</h2>") || strings.Contains(body, "<h2>Bankumsätze</h2>") {
		t.Error("leere Bereiche gezeigt")
	}
	// Name mit HTML wird maskiert
	_, body = c.get("/search?q=alpha")
	mustAll(t, "Kunde", body, "<h2>Kunden</h2>", "Alpha &lt;b&gt;GmbH&lt;/b&gt;")

	// eindeutige Nummer öffnet direkt (Groß/klein egal), ?alle=1 zeigt die Liste
	if _, _, path := c.getPath("/search?q=re-2026-0002"); path != "/invoices/2" {
		t.Errorf("Direktsprung Rechnung: %s", path)
	}
	if _, _, path := c.getPath("/search?q=A-100"); path != "/articles/1" {
		t.Errorf("Direktsprung Artikel: %s", path)
	}
	if _, _, path := c.getPath("/search?q=RE-2026-0002&alle=1"); path != "/search" {
		t.Errorf("alle: %s", path)
	}
	// Teil einer Nummer springt nicht
	if _, _, path := c.getPath("/search?q=RE-2026"); path != "/search" {
		t.Errorf("Teilnummer: %s", path)
	}

	_, body = c.get("/search?q=x")
	mustAll(t, "zu kurz", body, "mindestens 2 Zeichen")
	_, body = c.get("/search?q=" + strings.Repeat("a", 201))
	mustAll(t, "zu lang", body, "zu lang")
	_, body = c.get("/search?q=gibtsnicht")
	mustAll(t, "nichts", body, "Nichts gefunden zu „gibtsnicht“")
	_, body = c.get("/search?q=%3Cscript%3Ealert(1)%3C/script%3E")
	if strings.Contains(body, "<script>alert") {
		t.Error("Suchbegriff nicht maskiert")
	}
	_, body = c.get("/search")
	mustAll(t, "Hilfe", body, "Eine vollständige Nummer")

	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	resp, err := anon.Get(c.base + "/search?q=alpha")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Request.URL.Path != "/login" || strings.Contains(string(b), "Alpha") {
		t.Error("Suche ohne Anmeldung")
	}
}
