package web

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"billbird/internal/auth"
	"billbird/internal/store"
)

type client struct {
	t    *testing.T
	base string
	c    *http.Client
	csrf string
	app  *Server
}

func (c *client) srv() *Server { return c.app }

var csrfRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// getPath ruft path auf und liefert zusätzlich den Pfad nach allen Weiterleitungen.
func (c *client) getPath(path string) (int, string, string) {
	resp, err := c.c.Get(c.base + path)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Request.URL.Path
}

func (c *client) get(path string) (int, string) {
	resp, err := c.c.Get(c.base + path)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if m := csrfRe.FindSubmatch(b); m != nil {
		c.csrf = string(m[1])
	}
	return resp.StatusCode, string(b)
}

func (c *client) post(path string, form url.Values) (int, string, string) {
	if form == nil {
		form = url.Values{}
	}
	if form.Get("csrf") == "" {
		form.Set("csrf", c.csrf)
	}
	req, _ := http.NewRequest("POST", c.base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", c.base)
	resp, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if m := csrfRe.FindSubmatch(b); m != nil {
		c.csrf = string(m[1])
	}
	return resp.StatusCode, string(b), resp.Request.URL.Path
}

func setup(t *testing.T) (*store.Store, *client) { return setupWith(t, nil) }

func setupWith(t *testing.T, mod func(*Config)) (*store.Store, *client) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	h, _ := auth.HashPassword("ein-sehr-sicheres-passwort")
	if err := st.CreateUser("admin", h); err != nil {
		t.Fatal(err)
	}
	set := store.DefaultSettings()
	set.CompanyName, set.Street, set.Zip, set.City = "Test GmbH", "Hauptstr. 1", "12345", "Musterstadt"
	set.TaxNumber, set.IBAN, set.BIC = "123/456/78901", "DE02120300000000202051", "BYLADEM1001"
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	cfg := Config{SessionTTL: time.Hour, Issuer: "test"}
	if mod != nil {
		mod(&cfg)
	}
	srv, err := New(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return st, &client{t: t, base: ts.URL, c: &http.Client{Jar: jar}, app: srv}
}

func TestEndToEnd(t *testing.T) {
	st, c := setup(t)

	// Ohne Anmeldung kein Zugriff
	if _, _, path := c.post("/login", url.Values{"username": {"admin"}, "password": {"falsch-falsch-falsch"}}); path != "/login" {
		t.Fatal("falsches Passwort akzeptiert")
	}
	if code, body := c.get("/invoices"); code != 200 || !strings.Contains(body, "Anmelden") {
		t.Fatal("ungeschützte Seite")
	}
	if _, _, path := c.post("/login", url.Values{"username": {"admin"}, "password": {"ein-sehr-sicheres-passwort"}}); path != "/" {
		t.Fatalf("Login fehlgeschlagen: %s", path)
	}
	c.get("/")

	// CSRF-Schutz
	if code, _, _ := c.post("/customers", url.Values{"csrf": {"falsch"}, "name": {"X"}}); code != 403 {
		t.Fatalf("CSRF nicht geprüft: %d", code)
	}

	// Kunde und Rechnung
	_, _, path := c.post("/customers", url.Values{"name": {"Muster AG"}, "street": {"Weg 2"}, "zip": {"54321"}, "city": {"Stadt"}, "email": {"buchhaltung@muster.example"}})
	if path != "/customers/1" {
		t.Fatalf("Kunde: %s", path)
	}
	c.get("/invoices/new")
	_, _, path = c.post("/invoices", url.Values{
		"customer_id": {"1"}, "intro": {"Hallo"}, "closing": {"Bitte zahlen bis {faellig}"},
		"item_desc": {"Beratung", "Fahrtkosten", ""}, "item_qty": {"2,5", "1", "1"}, "item_unit": {"Std.", "pauschal", ""},
		"item_price": {"100", "30,00", ""}, "item_rate": {"19", "19", "19"},
	})
	if path != "/invoices/1" {
		t.Fatalf("Entwurf: %s", path)
	}
	inv, _ := st.Invoice(1)
	if inv.NetCents != 28000 || inv.TaxCents != 5320 || inv.GrossCents != 33320 || len(inv.Items) != 2 {
		t.Fatalf("Summen falsch: %+v", inv)
	}
	if code, body := c.get("/invoices/1/pdf"); code != 200 || !strings.HasPrefix(body, "%PDF") {
		t.Fatal("Vorschau-PDF fehlt")
	}

	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	inv, _ = st.Invoice(1)
	year := time.Now().In(store.Loc).Format("2006")
	if inv.Number != "RE-"+year+"-0001" || inv.Status != "open" || inv.DueDate == "" {
		t.Fatalf("Festschreiben: %+v", inv)
	}
	pdf, xml, err := st.Documents(1)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || !bytes.Contains(xml, []byte("<ram:GrandTotalAmount>333.20</ram:GrandTotalAmount>")) {
		t.Fatalf("Dokumente: %v\n%s", err, xml)
	}
	if !bytes.Contains(pdf, []byte("/EmbeddedFiles")) {
		t.Fatal("XML nicht im PDF eingebettet")
	}

	// Unveränderlich – auch direkt in der Datenbank
	inv.Items[0].PriceCents = 1
	if err := st.UpdateDraft(inv); err == nil {
		t.Fatal("festgeschriebene Rechnung geändert")
	}
	if err := st.DeleteDraft(1); err == nil {
		t.Fatal("festgeschriebene Rechnung gelöscht")
	}

	// Bankimport: Zahlung mit Rechnungsnummer wird automatisch zugeordnet
	csv := "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n" +
		"05.12." + year + ";05.12." + year + ";Muster AG;Zahlung RE " + year + " 0001 danke;DE89370400440532013000;333,20;EUR\n" +
		"06.12." + year + ";06.12." + year + ";Abo Kunde GmbH;Abo Dezember;DE44500105175407324931;59,50;EUR\n" +
		"07.12." + year + ";07.12." + year + ";Hosting;Server;DE00;-10,00;EUR\n"
	c.get("/bank")
	upload(t, c, csv)
	inv, _ = st.Invoice(1)
	if inv.Status != "paid" || inv.PaidAt != year+"-12-05" {
		t.Fatalf("Zahlung nicht zugeordnet: %s %s", inv.Status, inv.PaidAt)
	}
	// erneuter Import erzeugt keine Dubletten
	upload(t, c, csv)
	if txs, _ := st.Transactions("", 0, 100); len(txs) != 3 {
		t.Fatalf("Dubletten: %d", len(txs))
	}

	// Regel: Zahlungseingang erzeugt festgeschriebene, bezahlte Rechnung
	c.post("/customers", url.Values{"name": {"Abo Kunde GmbH"}})
	c.get("/rules/new")
	c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_counterparty": {"abo kunde"}, "customer_id": {"2"},
		"description": {"Abo {monat}"}, "rate": {"19"}, "auto_finalize": {"1"}})
	list, _ := st.Invoices(store.InvoiceFilter{})
	var fromRule *store.Invoice
	for i := range list {
		if list[i].Source == "bank" {
			fromRule, _ = st.Invoice(list[i].ID)
		}
	}
	if fromRule == nil || fromRule.GrossCents != 5950 || fromRule.NetCents != 5000 || fromRule.Status != "paid" ||
		fromRule.Number != "RE-"+year+"-0002" || fromRule.Items[0].Description != "Abo Dezember "+year {
		t.Fatalf("Regel: %+v", fromRule)
	}

	// Storno
	c.get("/invoices/1")
	c.post("/invoices/1/cancel", nil)
	orig, _ := st.Invoice(1)
	if orig.Status != "cancelled" || orig.CancelledByID == 0 {
		t.Fatalf("Storno: %+v", orig)
	}
	storno, _ := st.Invoice(orig.CancelledByID)
	if storno.GrossCents != -33320 || storno.Number != "RE-"+year+"-0003" || storno.CancelsNumber != orig.Number {
		t.Fatalf("Stornorechnung: %+v", storno)
	}
	_, sx, _ := st.Documents(storno.ID)
	if !bytes.Contains(sx, []byte("<ram:TypeCode>381</ram:TypeCode>")) || !bytes.Contains(sx, []byte("<ram:GrandTotalAmount>333.20</ram:GrandTotalAmount>")) {
		t.Fatalf("Storno-XML:\n%s", sx)
	}

	// API
	c.get("/account")
	_, body, _ := c.post("/account/tokens", url.Values{"name": {"stripe"}})
	tok := regexp.MustCompile(`erp_[A-Za-z0-9_-]+`).FindString(body)
	if tok == "" {
		t.Fatal("kein Token angezeigt")
	}
	apiCall := func(method, path, token, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, c.base+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if code, _ := apiCall("GET", "/api/v1/ping", "erp_falsch", ""); code != 401 {
		t.Fatal("API ohne gültiges Token")
	}
	req := `{"external_ref":"in_123","customer":{"external_ref":"cus_1","name":"Stripe Kunde","email":"s@example.com","city":"Berlin"},
		"items":[{"description":"Werbung Dezember","quantity":1,"unit":"Monat","unit_price_cents":5000,"tax_rate":19}],
		"paid_at":"` + year + `-12-01","finalize":true}`
	code, out := apiCall("POST", "/api/v1/invoices", tok, req)
	if code != 201 || out["status"] != "paid" || out["gross_cents"].(float64) != 5950 {
		t.Fatalf("API: %d %v", code, out)
	}
	code, out2 := apiCall("POST", "/api/v1/invoices", tok, req)
	if code != 200 || out2["existing"] != true || out2["id"] != out["id"] {
		t.Fatalf("API nicht idempotent: %d %v", code, out2)
	}
}

func upload(t *testing.T, c *client, data string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("csrf", c.csrf)
	fw, _ := mw.CreateFormFile("file", "umsaetze.csv")
	fw.Write([]byte(data))
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+"/bank/import", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", c.base)
	resp, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("Upload: %d", resp.StatusCode)
	}
}

func TestContainsNumber(t *testing.T) {
	if !containsNumber("Rechnung RE-2026-0001", "RE-2026-0001") || !containsNumber("re 2026 0001", "RE-2026-0001") {
		t.Fatal("nicht gefunden")
	}
	if containsNumber("RE-2026-00012", "RE-2026-0001") {
		t.Fatal("falscher Treffer")
	}
}

func TestValidIBAN(t *testing.T) {
	if !store.ValidIBAN("DE89370400440532013000") || store.ValidIBAN("DE89370400440532013001") {
		t.Fatal()
	}
}
