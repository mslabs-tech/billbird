package web

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"billbird/internal/mail"
	"billbird/internal/store"
)

// fakeSMTP nimmt beliebig viele Nachrichten an (ohne Authentifizierung).
func fakeSMTP(t *testing.T) (int, chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan string, 10)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				w := func(s string) { conn.Write([]byte(s + "\r\n")) }
				w("220 fake")
				var data strings.Builder
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case strings.HasPrefix(cmd, "DATA"):
						w("354 go")
						for {
							l, err := r.ReadString('\n')
							if err != nil || l == ".\r\n" {
								break
							}
							data.WriteString(l)
						}
						w("250 ok")
						got <- data.String()
					case strings.HasPrefix(cmd, "QUIT"):
						w("221 bye")
						return
					default:
						w("250 ok")
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
}

func (c *client) multipart(path string, fields url.Values, files map[string][]byte) (int, string, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("csrf", c.csrf)
	for k, vs := range fields {
		for _, v := range vs {
			mw.WriteField(k, v)
		}
	}
	for name, data := range files {
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write(data)
	}
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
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

func login(t *testing.T, c *client) {
	if _, _, path := c.post("/login", url.Values{"username": {"admin"}, "password": {"ein-sehr-sicheres-passwort"}}); path != "/" {
		t.Fatalf("Login fehlgeschlagen: %s", path)
	}
	c.get("/")
}

func TestFeatures(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	set, _ := st.Settings()
	set.Email = "chef@test.example"
	st.SaveSettings(set)
	login(t, c)
	now := time.Now().In(store.Loc)
	year := now.Format("2006")

	// ---------- wiederkehrende Rechnung: erstellen, festschreiben, versenden ----------
	c.post("/customers", url.Values{"name": {"Muster AG"}, "email": {"buchhaltung@muster.example"}})
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, store.Loc)
	c.get("/recurring/new")
	_, body, path := c.post("/recurring", url.Values{
		"name": {"Wartung"}, "customer_id": {"1"}, "interval_months": {"1"}, "next_date": {first.Format("2006-01-02")},
		"period": {"current"}, "subject": {"Wartung {monat}"}, "active": {"1"}, "auto_finalize": {"1"}, "auto_send": {"1"},
		"item_desc": {"Wartung {monat}"}, "item_qty": {"1"}, "item_price": {"100"}, "item_rate": {"19"},
	})
	if path != "/recurring" {
		t.Fatalf("Vorlage: %s %s", path, body)
	}
	c.post("/recurring/run", nil)
	c.post("/recurring/run", nil) // zweiter Lauf darf nichts doppelt erzeugen
	list, _ := st.Invoices(store.InvoiceFilter{})
	if len(list) != 1 {
		t.Fatalf("erwartet 1 Rechnung, %d", len(list))
	}
	inv, _ := st.Invoice(list[0].ID)
	month := monthNames[first.Month()-1] + " " + year
	if inv.Number == "" || inv.RecurringID != 1 || inv.SentAt == "" || inv.GrossCents != 11900 ||
		inv.Items[0].Description != "Wartung "+month || inv.ServiceFrom != first.Format("2006-01-02") {
		t.Fatalf("Rechnung aus Vorlage: %+v", inv)
	}
	select {
	case m := <-mails:
		for _, want := range []string{"To: buchhaltung@muster.example", inv.Number + ".pdf", inv.Number + ".xml"} {
			if !strings.Contains(m, want) {
				t.Fatalf("Mail ohne %q:\n%.600s", want, m)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("keine Mail versendet")
	}
	rc, _ := st.Recurring(1)
	if want := first.AddDate(0, 1, 0).Format("2006-01-02"); rc.NextDate != want {
		t.Fatalf("nächster Termin %s, erwartet %s", rc.NextDate, want)
	}

	// manueller Versand
	c.get(fmt.Sprintf("/invoices/%d", inv.ID))
	_, body, _ = c.post(fmt.Sprintf("/invoices/%d/send", inv.ID), url.Values{"to": {"a@x.example, b@x.example"}, "subject": {"Hallo"}, "body": {"Text"}})
	if !strings.Contains(body, "versendet") {
		t.Fatalf("Versand: %s", body)
	}
	<-mails
	if logs, _ := st.EmailLogs(inv.ID); len(logs) != 2 {
		t.Fatalf("Versandprotokoll: %d", len(logs))
	}

	// ---------- Beleg aus E-Rechnung ----------
	_, xml, _ := st.Documents(inv.ID)
	c.get("/receipts")
	_, body, path = c.multipart("/receipts/upload", nil, map[string][]byte{"lieferant.xml": xml})
	receipts, _ := st.Receipts(store.ReceiptFilter{})
	if len(receipts) != 1 || receipts[0].Supplier != "Test GmbH" || receipts[0].GrossCents != 11900 ||
		receipts[0].TaxCents != 1900 || receipts[0].ExternalNo != inv.Number || receipts[0].Source != "einvoice" {
		t.Fatalf("Beleg aus E-Rechnung (%s): %+v", path, receipts)
	}
	if !strings.Contains(body, "E-Rechnung") || !strings.Contains(body, "Wartung "+month) {
		t.Fatal("E-Rechnung wird nicht lesbar angezeigt")
	}
	// gleiche Datei nochmal: kein zweiter Beleg
	c.multipart("/receipts/upload", nil, map[string][]byte{"nochmal.xml": xml})
	if r, _ := st.Receipts(store.ReceiptFilter{}); len(r) != 1 {
		t.Fatalf("Beleg doppelt angelegt: %d", len(r))
	}
	full, _ := st.Receipt(receipts[0].ID)
	resp, err := c.c.Get(fmt.Sprintf("%s/receipts/files/%d", c.base, full.Files[0].ID))
	if err != nil || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("XML-Datei wird nicht als Text ausgeliefert: %v", resp.Header)
	}
	resp.Body.Close()

	// ---------- Abbuchungen: offener Beleg und Ausgaberegel ----------
	c.get("/rules")
	c.post("/expense-rules", url.Values{"name": {"Hosting"}, "active": {"1"}, "match_counterparty": {"hosting"},
		"category": {"software"}, "rate": {"19"}, "description": {"Server {monat}"}})
	csv := "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n" +
		"03.12." + year + ";03.12." + year + ";Test GmbH;" + inv.Number + ";DE02120300000000202051;-119,00;EUR\n" +
		"04.12." + year + ";04.12." + year + ";Hosting AG;Rechnung 4711;DE89370400440532013000;-11,90;EUR\n" +
		"05.12." + year + ";05.12." + year + ";Unbekannt;Irgendwas;DE44500105175407324931;-5,00;EUR\n"
	c.get("/bank")
	upload(t, c, csv)
	upload(t, c, csv)
	if txs, _ := st.Transactions("", 0, 100); len(txs) != 3 {
		t.Fatalf("Dubletten beim Import: %d", len(txs))
	}
	paid, _ := st.Receipt(receipts[0].ID)
	if paid.PaidAt != year+"-12-03" || paid.PaymentMethod != "bank" {
		t.Fatalf("Abbuchung nicht dem Beleg zugeordnet: %+v", paid)
	}
	all, _ := st.Receipts(store.ReceiptFilter{})
	var hosting *store.Receipt
	for i := range all {
		if all[i].Source == "rule" {
			hosting = &all[i]
		}
	}
	if hosting == nil || hosting.NetCents != 1000 || hosting.TaxCents != 190 || hosting.Category != "software" || hosting.PaidAt != year+"-12-04" {
		t.Fatalf("Ausgaberegel: %+v", hosting)
	}
	if open, _ := st.Transactions("new", 0, 100); len(open) != 1 || open[0].AmountCents != -500 {
		t.Fatalf("offene Buchungen: %+v", open)
	}

	// Beleg aus der verbleibenden Abbuchung erfassen (mit Datei)
	open, _ := st.Transactions("new", 0, 100)
	c.get(fmt.Sprintf("/receipts/new?tx=%d", open[0].ID))
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	c.multipart("/receipts", url.Values{"kind": {"expense"}, "tx": {fmt.Sprint(open[0].ID)}, "supplier": {"Parkhaus"},
		"date": {year + "-12-05"}, "category": {"reise"}, "gross": {"5,00"}, "rate": {"19"}}, map[string][]byte{"quittung.png": png})
	if open, _ := st.Transactions("new", 0, 100); len(open) != 0 {
		t.Fatalf("Buchung nicht zugeordnet: %+v", open)
	}

	// ---------- EÜR ----------
	e, err := st.EUR(year, false)
	if err != nil {
		t.Fatal(err)
	}
	// Einnahmen: 100 netto + 19 USt (Rechnung noch offen → 0); Ausgaben: 100 + 10 + 4,20 netto + Vorsteuer 19 + 1,90 + 0,80
	if e.IncomeTotal != 0 || e.ExpenseTotal != 10000+1000+420+1900+190+80 || e.Profit != -e.ExpenseTotal {
		t.Fatalf("EÜR: Einnahmen %d Ausgaben %d Gewinn %d %+v", e.IncomeTotal, e.ExpenseTotal, e.Profit, e.Expenses)
	}
	if code, body := c.get("/reports/euer"); code != 200 || !strings.Contains(body, "Betriebsausgaben") {
		t.Fatal("EÜR-Seite")
	}
	if code, body := c.get("/reports/euer.csv?jahr=" + year); code != 200 || !strings.Contains(body, "Summe Betriebsausgaben;;135,90") {
		t.Fatalf("EÜR-CSV: %s", body)
	}

	// Seiten ohne Fehler
	for _, p := range []string{"/", "/recurring", "/recurring/1", "/receipts", "/receipts?status=nofile", "/rules", "/expense-rules/1",
		"/bank?dir=out", "/bank?status=matched", "/bank/connect", "/settings", "/customers/1"} {
		if code, body := c.get(p); code != 200 {
			t.Fatalf("%s: %d %.300s", p, code, body)
		}
	}

	// Rückleitung der Bank ohne gültigen state
	resp, err = http.Get(c.base + "/bank/connect/callback?state=falsch&code=x")
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("Callback ohne state: %v %d", err, resp.StatusCode)
	}
	resp.Body.Close()
}
