package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

// Artikelstamm über die Oberfläche: anlegen, prüfen, Auswahl im Positionsformular, archivieren, löschen, Sicherheit.
func TestFlowArticles(t *testing.T) {
	st, c := setup(t)
	login(t, c)

	// ohne Artikel: Hinweis statt Auswahl
	_, body := c.get("/invoices/new")
	if strings.Contains(body, "data-article-picker") || !strings.Contains(body, "Artikelstamm") {
		t.Error("Hinweis auf Artikelstamm fehlt")
	}

	c.get("/articles/new")
	for name, f := range map[string]url.Values{
		"ohne Bezeichnung": {"name": {""}, "price": {"10"}},
		"Preis zu genau":   {"name": {"X"}, "price": {"1,005"}},
		"Preis Text":       {"name": {"X"}, "price": {"abc"}},
		"Satz":             {"name": {"X"}, "price": {"1"}, "rate": {"150"}},
	} {
		if _, body, _ := c.post("/articles", f); !strings.Contains(body, `class="flash error"`) {
			t.Errorf("%s angenommen", name)
		}
	}
	if l, _ := st.Articles(true, ""); len(l) != 0 {
		t.Fatalf("ungültige Artikel gespeichert: %d", len(l))
	}
	_, body, path := c.post("/articles", url.Values{"number": {"W-01"}, "name": {"Wartung"}, "description": {"Wartung & Pflege\nmonatlich"},
		"unit": {"Monat"}, "price": {"59,50"}, "rate": {"19"}, "price_gross": {"1"}})
	if path != "/articles" || !strings.Contains(body, "Wartung") || !strings.Contains(body, "59,50 €") {
		t.Fatalf("Anlegen: %s %s", path, flashOf(body))
	}
	c.post("/articles", url.Values{"name": {"Buch"}, "unit": {"Stück"}, "price": {"24,90"}, "rate": {"7"}})
	if _, body, _ := c.post("/articles", url.Values{"number": {"W-01"}, "name": {"Doppelt"}, "price": {"1"}}); !strings.Contains(body, "schon vergeben") {
		t.Errorf("doppelte Nummer: %s", flashOf(body))
	}
	l, _ := st.Articles(false, "")
	if len(l) != 2 || l[0].Number != "W-01" || l[0].PriceCents != 5950 || !l[0].PriceGross || l[0].RateBP != 1900 || l[1].RateBP != 700 || l[1].PriceGross {
		t.Fatalf("gespeichert: %+v", l)
	}

	// Auswahl in Rechnung, Angebot und Vorlage; Werte als Datenattribute, Text HTML-maskiert
	for _, p := range []string{"/invoices/new", "/quotes/new", "/recurring/new"} {
		_, body := c.get(p)
		if !strings.Contains(body, `data-article-picker`) ||
			!strings.Contains(body, "data-text=\"Wartung &amp; Pflege\nmonatlich\" data-unit=\"Monat\" data-price=\"5950\" data-gross=\"true\" data-rate=\"1900\"") ||
			!strings.Contains(body, `data-price="2490" data-gross="false" data-rate="700"`) {
			t.Errorf("%s: Artikelauswahl fehlt oder falsch", p)
		}
	}

	// ändern, archivieren: nicht mehr in der Auswahl
	c.get("/articles/1")
	c.post("/articles/1", url.Values{"number": {"W-01"}, "name": {"Wartung"}, "unit": {"Monat"}, "price": {"64,00"}, "rate": {"19"}, "archived": {"1"}})
	if a, _ := st.Article(1); !a.Archived || a.PriceCents != 6400 || a.PriceGross {
		t.Errorf("geändert: %+v", a)
	}
	_, body = c.get("/invoices/new")
	if strings.Contains(body, `data-price="6400"`) {
		t.Error("archivierter Artikel in der Auswahl")
	}
	if _, body := c.get("/articles"); strings.Contains(body, "Wartung") {
		t.Error("archivierter Artikel in der Liste")
	}
	if _, body := c.get("/articles?archiv=1"); !strings.Contains(body, "archiviert") {
		t.Error("Archiv")
	}

	// Sicherheit
	if code, _, _ := c.post("/articles/2/delete", url.Values{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	for _, p := range []string{"/articles", "/articles/2"} {
		resp, err := anon.Get(c.base + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Request.URL.Path != "/login" || strings.Contains(string(b), "24,90") {
			t.Errorf("%s ohne Anmeldung erreichbar", p)
		}
	}
	resp, _ := anon.PostForm(c.base+"/articles", url.Values{"name": {"Fremd"}, "price": {"1"}})
	resp.Body.Close()
	if l, _ := st.Articles(true, "Fremd"); len(l) != 0 {
		t.Error("ohne Anmeldung angelegt")
	}

	// löschen
	c.get("/articles/2")
	_, body, _ = c.post("/articles/2/delete", nil)
	if _, err := st.Article(2); err == nil || !strings.Contains(body, "bleiben unverändert") {
		t.Errorf("löschen: %v %s", err, flashOf(body))
	}
	if code, _ := c.get("/articles/2"); code != 404 {
		t.Errorf("gelöschter Artikel: %d", code)
	}
}

// Kleinunternehmer: kein Steuersatz, Preis ist Endpreis.
func TestArticlesSmallBusiness(t *testing.T) {
	st, c := setup(t)
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	login(t, c)
	_, body := c.get("/articles/new")
	if strings.Contains(body, `name="rate"`) || !strings.Contains(body, "Endpreis") {
		t.Error("Formular zeigt Steuersatz")
	}
	c.post("/articles", url.Values{"name": {"Beratung"}, "price": {"80"}, "rate": {"19"}})
	if a, err := st.Article(1); err != nil || a.PriceCents != 8000 || !a.PriceGross {
		t.Errorf("%v %+v", err, a)
	}
}
