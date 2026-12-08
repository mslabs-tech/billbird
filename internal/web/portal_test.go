package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"billbird/internal/mail"
	"billbird/internal/store"
)

var portalURLRe = regexp.MustCompile(`https?://[^\s"<]+/p/([A-Za-z0-9_-]{43})`)

// anon ruft eine Portal-Adresse ohne Sitzung auf.
func anon(t *testing.T, u string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func portalInvoice(t *testing.T, c *client, cust string) int64 {
	t.Helper()
	_, _, path := c.post("/invoices", url.Values{"customer_id": {cust}, "issue_date": {"2026-03-02"}, "item_desc": {"Leistung"},
		"item_qty": {"1"}, "item_price": {"100"}, "item_rate": {"19"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	return id
}

func TestPortal(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde A"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.post("/customers", url.Values{"name": {"Kunde B"}, "street": {"Weg 2"}, "zip": {"10115"}, "city": {"Berlin"}})
	a1, a2, b1 := portalInvoice(t, c, "1"), portalInvoice(t, c, "1"), portalInvoice(t, c, "2")
	invA1, _ := st.Invoice(a1)
	invB1, _ := st.Invoice(b1)
	_, _, draftPath := c.post("/invoices", url.Values{"customer_id": {"1"}, "item_desc": {"Entwurf"}, "item_qty": {"1"}, "item_price": {"5"}, "item_rate": {"19"}})
	var draftID int64
	fmt.Sscanf(draftPath, "/invoices/%d", &draftID)

	// Karte auf Kunden- und Rechnungsseite, nicht beim Entwurf
	if _, body := c.get("/customers/1"); !strings.Contains(body, `name="kind" value="customer"`) {
		t.Error("Karte auf der Kundenseite fehlt")
	}
	if _, body := c.get(fmt.Sprintf("/invoices/%d", draftID)); strings.Contains(body, `id="portal"`) {
		t.Error("Karte beim Entwurf")
	}
	if _, body, _ := c.post("/portal/links", url.Values{"kind": {"invoice"}, "id": {fmt.Sprint(draftID)}, "back": {"/invoices"}}); !strings.Contains(flashOf(body), "nur für festgeschriebene") {
		t.Errorf("Link für Entwurf: %s", flashOf(body))
	}

	// Kunden-Link erzeugen: Adresse wird einmal angezeigt, gespeichert ist nur der Hash
	_, body, _ := c.post("/portal/links", url.Values{"kind": {"customer"}, "id": {"1"}, "back": {"/customers/1"}})
	m := portalURLRe.FindStringSubmatch(body)
	if m == nil || !strings.Contains(body, "nicht noch einmal angezeigt") {
		t.Fatalf("kein Link: %s", body)
	}
	custURL, token := m[0], m[1]
	if _, err := st.PortalLinkByHash(token); err == nil {
		t.Error("Token im Klartext gespeichert")
	}
	if _, err := st.PortalLinkByHash(hashToken(token)); err != nil {
		t.Errorf("Hash nicht gespeichert: %v", err)
	}

	// öffentlicher Abruf: eigene festgeschriebene Rechnungen, keine fremden, kein Entwurf, keine Cookies
	resp, page := anon(t, custURL)
	if resp.StatusCode != 200 || !strings.Contains(page, invA1.Number) || strings.Contains(page, invB1.Number) || !strings.Contains(page, "Test GmbH") {
		t.Fatalf("Portal: %d\n%s", resp.StatusCode, page)
	}
	if resp.Header.Get("Set-Cookie") != "" || resp.Header.Get("X-Robots-Tag") != "noindex, nofollow" ||
		resp.Header.Get("Referrer-Policy") != "no-referrer" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Kopfzeilen: %v", resp.Header)
	}
	if strings.Count(page, "/rechnung/") != 6 { // zwei offene Rechnungen × PDF, XML und GiroCode
		t.Errorf("Downloads: %d", strings.Count(page, "/rechnung/"))
	}
	resp, pdf := anon(t, fmt.Sprintf("%s/rechnung/%d/pdf", custURL, a2))
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(pdf, "%PDF") {
		t.Errorf("PDF: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp, xml := anon(t, fmt.Sprintf("%s/rechnung/%d/xml", custURL, a1)); resp.StatusCode != 200 || !strings.Contains(xml, invA1.Number) {
		t.Errorf("XML: %d", resp.StatusCode)
	}
	for _, p := range []string{fmt.Sprintf("/rechnung/%d/pdf", b1), fmt.Sprintf("/rechnung/%d/pdf", draftID), "/angebot/1/pdf",
		"/mahnung/1/pdf", fmt.Sprintf("/rechnung/%d/exe", a1), "/rechnung/x/pdf"} {
		if resp, _ := anon(t, custURL+p); resp.StatusCode != 404 {
			t.Errorf("fremdes/unbekanntes Dokument %s: %d", p, resp.StatusCode)
		}
	}
	if l, _ := st.PortalLinks(store.PortalLinkFilter{Kind: "customer", TargetID: 1}); len(l) != 1 || l[0].Uses < 3 {
		t.Errorf("Abrufe: %+v", l)
	}
	if logs, _ := st.AuditLog(30); !strings.Contains(fmt.Sprint(logs), "dokument abgerufen") {
		t.Error("Download nicht protokolliert")
	}

	// Dokument-Link: nur diese Rechnung
	_, body, _ = c.post("/portal/links", url.Values{"kind": {"invoice"}, "id": {fmt.Sprint(b1)}, "expires": {"2099-12-31"}})
	docURL := portalURLRe.FindString(body)
	if _, page := anon(t, docURL); !strings.Contains(page, invB1.Number) || strings.Contains(page, invA1.Number) {
		t.Error("Dokument-Link zeigt mehr als die Rechnung")
	}
	if resp, _ := anon(t, fmt.Sprintf("%s/rechnung/%d/pdf", docURL, a1)); resp.StatusCode != 404 {
		t.Error("Dokument-Link öffnet andere Rechnung")
	}
	if _, body := c.get(fmt.Sprintf("/invoices/%d", b1)); !strings.Contains(body, "31.12.2099") || !strings.Contains(body, "1 aktiv") {
		t.Error("Link auf der Rechnungsseite nicht gelistet")
	}

	// Übersicht und Widerruf
	_, body = c.get("/portal")
	if !strings.Contains(body, "Kunde A") || !strings.Contains(body, invB1.Number) {
		t.Error("Übersicht")
	}
	links, _ := st.PortalLinks(store.PortalLinkFilter{Kind: "customer", TargetID: 1})
	c.post(fmt.Sprintf("/portal/links/%d/revoke", links[0].ID), url.Values{"back": {"https://boese.example/"}})
	if resp, page := anon(t, custURL); resp.StatusCode != 404 || !strings.Contains(page, "nicht (mehr) gültig") {
		t.Errorf("nach Widerruf: %d", resp.StatusCode)
	}
	if resp, _ := anon(t, fmt.Sprintf("%s/rechnung/%d/pdf", custURL, a1)); resp.StatusCode != 404 {
		t.Error("Download nach Widerruf")
	}
	_, body, _ = c.post("/portal/revoke-all", nil)
	if !strings.Contains(flashOf(body), "1 Link(s) widerrufen") {
		t.Errorf("alle widerrufen: %s", flashOf(body))
	}
	if resp, _ := anon(t, docURL); resp.StatusCode != 404 {
		t.Error("Dokument-Link nach „alle widerrufen“")
	}
}

// Ungültige Tokens: gleiche Antwort wie widerrufene, nach 10 Fehlversuchen je IP gesperrt – auch für gültige Links.
func TestPortalLimiter(t *testing.T) {
	_, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde A"}})
	_, body, _ := c.post("/portal/links", url.Values{"kind": {"customer"}, "id": {"1"}})
	good := portalURLRe.FindString(body)
	if resp, _ := anon(t, good); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	for i := 0; i < 10; i++ {
		tok := "kurz"
		if i%2 == 0 {
			tok = strings.Repeat("A", 43)
		}
		if resp, _ := anon(t, c.base+"/p/"+tok); resp.StatusCode != 404 {
			t.Fatalf("Versuch %d: %d", i, resp.StatusCode)
		}
	}
	if resp, _ := anon(t, good); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("nach 10 Fehlversuchen: %d", resp.StatusCode)
	}
	// Anmeldung bleibt davon unberührt
	if _, _, path := c.post("/login", url.Values{"username": {"admin"}, "password": {"ein-sehr-sicheres-passwort"}}); path != "/" {
		t.Errorf("Login gesperrt: %s", path)
	}
	if logPath("/p/"+strings.Repeat("A", 43)+"/rechnung/1/pdf") != "/p/…" || logPath("/portal") != "/portal" {
		t.Error("Token im Zugriffsprotokoll")
	}
}

// {link} im E-Mail-Text: neuer Link zum Dokument; ohne ERP_BASE_URL schlägt der Versand mit klarer Meldung fehl.
func TestPortalMailLink(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
		cfg.BaseURL = "https://billbird.example"
	})
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde A"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	id := portalInvoice(t, c, "1")
	inv, _ := st.Invoice(id)
	c.post(fmt.Sprintf("/invoices/%d/send", id), url.Values{"to": {"kunde@kunde.example"}, "subject": {"Rechnung"},
		"body": {"Ihre Rechnung online: {link}\n\nGruß"}})
	var raw string
	select {
	case raw = <-mails:
	case <-time.After(5 * time.Second):
		t.Fatal("keine E-Mail")
	}
	raw = strings.ReplaceAll(raw, "=\r\n", "")
	m := regexp.MustCompile(`https://billbird\.example/p/([A-Za-z0-9_-]{43})`).FindStringSubmatch(raw)
	if m == nil || strings.Contains(raw, "{link}") {
		t.Fatalf("Link fehlt in der E-Mail:\n%s", raw)
	}
	// der Link gehört zu genau dieser Rechnung und funktioniert (Adresse auf den Testserver umgeschrieben)
	resp, page := anon(t, c.base+"/p/"+m[1])
	if resp.StatusCode != 200 || !strings.Contains(page, inv.Number) {
		t.Errorf("Link aus E-Mail: %d", resp.StatusCode)
	}
	if ls, _ := st.PortalLinks(store.PortalLinkFilter{Kind: "invoice", TargetID: id}); len(ls) != 1 || ls[0].CreatedBy != "admin" {
		t.Errorf("Link nicht gespeichert: %+v", ls)
	}
	// das Versandprotokoll enthält den Link nicht (nur Betreff und Empfänger)
	logs, _ := st.EmailLogs(id)
	if len(logs) != 1 || strings.Contains(fmt.Sprintf("%+v", logs[0]), m[1]) {
		t.Errorf("Protokoll: %+v", logs)
	}

	// ohne ERP_BASE_URL: Fehler im Postausgang, kein Link angelegt
	port2, _ := fakeSMTP(t)
	st2, c2 := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port2, From: "rechnung@test.example", Mode: "none"}
	})
	login(t, c2)
	c2.post("/customers", url.Values{"name": {"Kunde A"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	id2 := portalInvoice(t, c2, "1")
	_, body, _ := c2.post(fmt.Sprintf("/invoices/%d/send", id2), url.Values{"to": {"kunde@kunde.example"}, "subject": {"Rechnung"}, "body": {"{link}"}})
	if !strings.Contains(body, "ERP_BASE_URL") {
		t.Errorf("Meldung: %s", flashOf(body))
	}
	if logs, _ := st2.EmailLogs(id2); len(logs) != 1 || !strings.Contains(logs[0].Error, "ERP_BASE_URL") {
		t.Errorf("Postausgang: %+v", logs)
	}
	if ls, _ := st2.PortalLinks(store.PortalLinkFilter{}); len(ls) != 0 {
		t.Errorf("Link trotz Fehler: %+v", ls)
	}
}
