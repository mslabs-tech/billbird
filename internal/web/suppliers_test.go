package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

// Lieferanten über die Oberfläche: anlegen, prüfen, aus Belegen entstehen und verknüpfen, Übersicht mit Summen,
// zusammenführen, Schreibweise entfernen, löschen nur ohne Belege, Suche, Sicherheit.
func TestFlowSuppliers(t *testing.T) {
	st, c := setup(t)
	login(t, c)

	c.get("/suppliers/new")
	for name, f := range map[string]url.Values{
		"ohne Name":   {"name": {" "}},
		"IBAN falsch": {"name": {"Hosting AG"}, "iban": {"DE89370400440532013001"}},
	} {
		if _, body, _ := c.post("/suppliers", f); !strings.Contains(body, `class="flash error"`) {
			t.Errorf("%s angenommen", name)
		}
	}
	_, body, path := c.post("/suppliers", url.Values{"name": {"Hosting AG"}, "city": {"Berlin"}, "iban": {"de89 3704 0044 0532 0130 00"}})
	if path != "/suppliers/1" || !strings.Contains(body, "Lieferant gespeichert") {
		t.Fatalf("anlegen: %s %s", path, flashOf(body))
	}
	if x, _ := st.Supplier(1); x.Number != "L-00001" || x.IBAN != "DE89370400440532013000" {
		t.Errorf("gespeichert: %+v", x)
	}
	if _, body, _ := c.post("/suppliers", url.Values{"name": {"HOSTING AG"}}); !strings.Contains(body, "gibt es schon (L-00001)") {
		t.Errorf("doppelt: %s", flashOf(body))
	}

	// Belegformular schlägt Lieferanten vor; Beleg mit anderer Schreibweise wird verknüpft
	_, body = c.get("/receipts/new?supplier=1")
	mustAll(t, "Belegformular", body, `list="supplier-names"`, `<option value="Hosting AG">`, `name="supplier" value="Hosting AG"`)
	rf := func(supplier, date, gross string) url.Values {
		return url.Values{"kind": {"expense"}, "date": {date}, "supplier": {supplier}, "description": {"Server"},
			"category": {"software"}, "gross": {gross}, "rate": {"19"}}
	}
	_, body, _ = c.post("/receipts", rf("hosting ag", "2026-11-03", "11,90"))
	if strings.Contains(body, "Neuer Lieferant") {
		t.Error("bekannter Lieferant neu angelegt")
	}
	c.get("/receipts/new")
	c.post("/receipts", rf("Hosting AG", "2025-12-30", "23,80"))
	// neuer Name → neuer Lieferant
	c.get("/receipts/new")
	_, body, _ = c.post("/receipts", rf("Hosting Aktiengesellschaft", "2026-11-20", "5,95"))
	mustAll(t, "neu", body, "Neuer Lieferant „Hosting Aktiengesellschaft“ angelegt.", `href="/suppliers/2">Lieferant öffnen`)

	// Übersicht: 2026: 1 Beleg 11,90; 2025: 1 Beleg 23,80; Summe 35,70
	_, body = c.get("/suppliers")
	mustAll(t, "Liste", body, "L-00001", "35,70 €", "L-00002", "5,95 €")
	_, body = c.get("/suppliers/1")
	mustAll(t, "Detail", body, "2026: 1 Beleg, 11,90 €", "2025: 1 Beleg, 23,80 €", "(hosting ag)")

	// zusammenführen: 2 → 1, Schreibweise bleibt als Alias
	c.get("/suppliers/2")
	if _, body, _ := c.post("/suppliers/2/merge", url.Values{"into": {"2"}}); !strings.Contains(body, "anderen Lieferanten") {
		t.Errorf("mit sich selbst: %s", flashOf(body))
	}
	_, body, path = c.post("/suppliers/2/merge", url.Values{"into": {"1"}})
	if path != "/suppliers/1" || !strings.Contains(body, "zusammengeführt") || !strings.Contains(body, "Weitere Schreibweisen") {
		t.Fatalf("zusammenführen: %s %s", path, flashOf(body))
	}
	if x, _ := st.Supplier(1); x.ReceiptCount != 3 || x.GrossCents != 4165 {
		t.Errorf("nach Zusammenführen: %+v", x)
	}
	c.get("/receipts/new")
	if _, body, _ := c.post("/receipts", rf("HOSTING AKTIENGESELLSCHAFT", "2026-12-01", "1,00")); strings.Contains(body, "Neuer Lieferant") {
		t.Error("Alias nicht erkannt")
	}
	c.get("/suppliers/1")
	c.post("/suppliers/1/alias/delete", url.Values{"name": {"Hosting Aktiengesellschaft"}})
	if x, _ := st.Supplier(1); len(x.Aliases) != 0 {
		t.Errorf("Alias: %v", x.Aliases)
	}

	// löschen nur ohne Belege
	if _, body, _ := c.post("/suppliers/1/delete", nil); !strings.Contains(body, "archivieren statt löschen") {
		t.Errorf("mit Belegen gelöscht: %s", flashOf(body))
	}
	_, _, leer := c.post("/suppliers", url.Values{"name": {"Leer KG"}})
	if _, body, path := c.post(leer+"/delete", nil); path != "/suppliers" || !strings.Contains(body, "Lieferant gelöscht") {
		t.Errorf("löschen: %s %s", path, flashOf(body))
	}

	// Schnellsuche: Nummer öffnet den Lieferanten
	if _, _, path := c.getPath("/search?q=l-00001"); path != "/suppliers/1" {
		t.Errorf("Suche: %s", path)
	}
	_, body = c.get("/search?q=hosting")
	mustAll(t, "Suche", body, "<h2>Lieferanten</h2>")

	// Sicherheit
	if code, _, _ := c.post("/suppliers/1", url.Values{"name": {"Hack"}, "csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	for _, p := range []string{"/suppliers", "/suppliers/1"} {
		resp, err := anon.Get(c.base + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Request.URL.Path != "/login" || strings.Contains(string(b), "Hosting") {
			t.Errorf("%s ohne Anmeldung", p)
		}
	}
	if x, _ := st.Supplier(1); x.Name != "Hosting AG" {
		t.Errorf("Angriff hat umbenannt: %s", x.Name)
	}
}
