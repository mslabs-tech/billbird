package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

// Bankliste: Suche, Jahr, Zeitraum, Summen, CSV-Export mit demselben Filter; nach einer
// Aktion bleibt der Filter erhalten, fremde Ziele in ret werden nicht übernommen.
func TestBankFilter(t *testing.T) {
	st, c := setup(t)
	if _, _, path := c.getPath("/bank/export.csv"); path != "/login" {
		t.Errorf("Export ohne Login: %s", path)
	}
	login(t, c)
	c.get("/bank")
	c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(ruleCSVHead +
		"31.12.2025;31.12.2025;Abo Kunde;Dauerauftrag Dezember;DE44500105175407324931;20,00;EUR\n" +
		"02.01.2026;02.01.2026;Abo Kunde;Dauerauftrag Januar;DE44500105175407324931;20,00;EUR\n" +
		"15.01.2026;15.01.2026;Hosting AG;Server Januar;DE89370400440532013000;-19,99;EUR\n" +
		"01.02.2026;01.02.2026;=HYPERLINK(\"x\") GmbH;Projekt;DE02120300000000202051;123,45;EUR\n")})

	_, body := c.get("/bank?status=all&q=abo")
	if !strings.Contains(body, "Dauerauftrag Dezember") || !strings.Contains(body, "Dauerauftrag Januar") || strings.Contains(body, "Server Januar") {
		t.Error("Suche nach Name")
	}
	if !strings.Contains(body, "2 Buchung(en) · Eingänge 40,00 € · Abbuchungen 0,00 €") {
		t.Errorf("Summe: %s", body[strings.Index(body, "<tfoot"):][:300])
	}
	_, body = c.get("/bank?status=all&von=2026-01-01&bis=2026-01-31")
	if !strings.Contains(body, "2 Buchung(en) · Eingänge 20,00 € · Abbuchungen -19,99 €") {
		t.Errorf("Zeitraum: %s", body[strings.Index(body, "<tfoot"):][:300])
	}
	if _, body = c.get("/bank?status=all&jahr=2025"); !strings.Contains(body, "1 Buchung(en)") || !strings.Contains(body, "Filter zurücksetzen") {
		t.Error("Jahr")
	}
	if _, body = c.get("/bank?status=all&von=31.12.2025"); !strings.Contains(body, "Nicht berücksichtigt (ungültig): Datum von.") {
		t.Error("ungültiges Datum nicht gemeldet")
	}
	// Reiter behalten den Filter
	if _, body = c.get("/bank?status=all&q=abo"); !strings.Contains(body, `href="/bank?dir=in&amp;q=abo&amp;status=all"`) {
		t.Error("Richtungsreiter ohne Filter")
	}

	// Export: alle Treffer zum Filter, Formeln entschärft
	resp, err := c.c.Get(c.base + "/bank/export.csv?status=all&jahr=2026")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	csv := string(b)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") ||
		strings.Count(csv, "\n") != 4 || strings.Contains(csv, "Dezember") ||
		!strings.Contains(csv, "2026-01-15;2026-01-15;Hosting AG;DE89370400440532013000;Server Januar;-19,99;EUR;neu;;;") ||
		!strings.Contains(csv, "'=HYPERLINK") {
		t.Errorf("CSV (%d):\n%s", resp.StatusCode, csv)
	}

	// Aktion behält den Filter (Ziel neu aufgebaut), fremde Ziele werden verworfen
	txs, _ := st.FindTransactions(store.TxFilter{Q: "Hosting"})
	if len(txs) != 1 {
		t.Fatal("Buchung fehlt")
	}
	c.get("/bank")
	noFollow := &http.Client{Jar: c.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	post := func(form url.Values) string {
		t.Helper()
		form.Set("csrf", c.csrf)
		req, _ := http.NewRequest("POST", fmt.Sprintf("%s/bank/%d/status", c.base, txs[0].ID), strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", c.base)
		resp, err := noFollow.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.Header.Get("Location")
	}
	ret := url.Values{"status": {"new"}, "q": {"hosting"}, "jahr": {"2026"}, "x": {"y"}}.Encode()
	if loc := post(url.Values{"status": {"ignored"}, "note": {"Privat"}, "ret": {ret}}); loc != "/bank?jahr=2026&q=hosting&status=new" {
		t.Errorf("Weiterleitung: %q", loc)
	}
	if tx, _ := st.Transaction(txs[0].ID); tx.Status != "ignored" || tx.Note != "Privat" {
		t.Errorf("Status: %+v", tx)
	}
	if loc := post(url.Values{"status": {"new"}, "ret": {"//evil.example/x"}}); loc != "/bank?status=new" {
		t.Errorf("fremdes Ziel: %q", loc)
	}
}
