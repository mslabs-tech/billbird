package web

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"testing"

	billmail "billbird/internal/mail"
	"billbird/internal/store"
)

// Versand mit Cc und Bcc, Protokoll je Dokument und Postausgang mit Filtern.
func TestFlowOutbox(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = billmail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	set, _ := st.Settings()
	set.Email, set.EmailBCC = "chef@test.example", true
	st.SaveSettings(set)
	login(t, c)
	if _, body := c.get("/outbox"); !strings.Contains(body, "Noch nichts versendet") {
		t.Error("leerer Postausgang")
	}
	c.post("/customers", url.Values{"name": {"Muster AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}, "email": {"kunde@muster.example"}})
	_, _, path := c.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {"2026-12-01"}, "item_desc": {"Beratung"},
		"item_qty": {"1"}, "item_price": {"100"}, "item_rate": {"19"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	inv, _ := st.Invoice(id)
	send := fmt.Sprintf("/invoices/%d/send", id)
	if _, body := c.get(fmt.Sprintf("/invoices/%d", id)); !strings.Contains(body, `name="cc"`) || !strings.Contains(body, `name="bcc"`) {
		t.Fatal("Cc/Bcc fehlen im Formular")
	}
	// ungültige Kopie-Adresse: nichts versendet, nichts protokolliert
	for name, f := range map[string]url.Values{
		"Cc ungültig":  {"to": {"kunde@muster.example"}, "cc": {"kein-at"}, "subject": {"x"}},
		"Bcc ungültig": {"to": {"kunde@muster.example"}, "bcc": {"a@b.example, ???"}, "subject": {"x"}},
		"zu viele":     {"to": {strings.Repeat("a@b.example,", 15)}, "cc": {strings.Repeat("c@d.example,", 6)}, "subject": {"x"}},
	} {
		if _, body, _ := c.post(send, f); !strings.Contains(flashOf(body), "Nicht versendet") {
			t.Errorf("%s: %s", name, flashOf(body))
		}
	}
	_, body, _ := c.post(send, url.Values{"to": {"kunde@muster.example"}, "cc": {"buchhaltung@muster.example"},
		"bcc": {"archiv@test.example"}, "subject": {"Rechnung " + inv.Number}, "body": {"Hallo"}})
	if !strings.Contains(flashOf(body), "versendet") || !strings.Contains(flashOf(body), "Cc: buchhaltung@muster.example") {
		t.Fatalf("Versand: %s", flashOf(body))
	}
	m, err := mail.ReadMessage(strings.NewReader(<-mails))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Cc") != "buchhaltung@muster.example" || m.Header.Get("Bcc") != "" {
		t.Errorf("Kopf: %v", m.Header)
	}
	logs, _ := st.EmailLogs(id)
	if len(logs) != 1 || logs[0].DocKind != "invoice" || logs[0].Cc != "buchhaltung@muster.example" ||
		logs[0].Bcc != "archiv@test.example, chef@test.example" || logs[0].Attachments != inv.Number+".pdf, "+inv.Number+".xml" || logs[0].Error != "" {
		t.Errorf("Protokoll: %+v", logs)
	}
	if !strings.Contains(body, "Cc: buchhaltung@muster.example") || !strings.Contains(body, "Anhänge: "+inv.Number+".pdf") {
		t.Error("Protokoll auf der Rechnung")
	}

	// Postausgang: Eintrag mit Link, Filter nach Art, Fehler und Suche
	_, out := c.get("/outbox")
	if !strings.Contains(out, fmt.Sprintf(`<a href="/invoices/%d">%s</a>`, id, inv.Number)) || !strings.Contains(out, "Muster AG") {
		t.Errorf("Postausgang: %s", out)
	}
	for q, want := range map[string]bool{
		"?art=invoice": true, "?art=quote": false, "?art=failed": false, "?q=buchhaltung": true, "?q=gibtsnicht": false,
		"?art=unsinn": true, "?jahr=1999": false,
	} {
		if _, out := c.get("/outbox" + q); strings.Contains(out, "Muster AG") != want {
			t.Errorf("Filter %s: erwartet %v", q, want)
		}
	}
	// Fehlversuch wird protokolliert: Mailserver nicht erreichbar
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	st2, c2 := setupWith(t, func(cfg *Config) {
		cfg.Mail = billmail.Config{Host: "127.0.0.1", Port: dead, From: "rechnung@test.example", Mode: "none"}
	})
	login(t, c2)
	c2.post("/customers", url.Values{"name": {"K"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	_, _, path = c2.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {"2026-12-01"}, "item_desc": {"x"},
		"item_qty": {"1"}, "item_price": {"10"}, "item_rate": {"19"}})
	fmt.Sscanf(path, "/invoices/%d", &id)
	c2.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	if _, body, _ := c2.post(fmt.Sprintf("/invoices/%d/send", id), url.Values{"to": {"k@k.example"}, "subject": {"x"}}); !strings.Contains(flashOf(body), "fehlgeschlagen") {
		t.Errorf("Fehlversuch: %s", flashOf(body))
	}
	if l, _ := st2.Outbox(store.OutboxFilter{Failed: true}); len(l) != 1 || l[0].Error == "" {
		t.Errorf("Fehlversuch nicht protokolliert: %+v", l)
	}
	if inv, _ := st2.Invoice(id); inv.SentAt != "" {
		t.Error("trotz Fehler als versendet markiert")
	}
	if _, out := c2.get("/outbox?art=failed"); !strings.Contains(out, "fehlgeschlagen") {
		t.Error("Fehlversuch nicht im Postausgang")
	}
}
