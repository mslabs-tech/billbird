package web

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"billbird/internal/mail"
	"billbird/internal/store"
)

// Mahnwesen über die Oberfläche: Einstellungen, Übersicht, Erstellen, PDF, Versand, Sicherheit.
func TestFlowDunning(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}, "email": {"buchhaltung@kunde.example"}})

	// Einstellungen: Gebühren je Stufe, Frist; ungültige Gebühr wird abgelehnt
	c.get("/settings")
	set, _ := st.Settings()
	form := url.Values{"company_name": {set.CompanyName}, "street": {set.Street}, "zip": {set.Zip}, "city": {set.City}, "country": {"DE"},
		"tax_number": {set.TaxNumber}, "iban": {set.IBAN}, "bic": {set.BIC}, "invoice_prefix": {set.InvoicePrefix},
		"number_digits": {"4"}, "payment_days": {"14"}, "default_tax_rate": {"19"}, "customer_prefix": {"K-"},
		"email_subject": {set.EmailSubject}, "email_body": {set.EmailBody},
		"dunning_days": {"10"}, "dunning_fee_0": {"0"}, "dunning_fee_1": {""}, "dunning_fee_2": {"2,50"}, "dunning_fee_3": {"-1"},
		"dunning_subject": {"{stufe} {nummer}"}, "dunning_body": {"Bitte {gesamt} bis {frist} zahlen. {firma}"},
		"dunning_text_0": {""}, "dunning_text_1": {"Offen: {offen}"}, "dunning_text_2": {"Gesamt {gesamt}"}, "dunning_text_3": {""}}
	if _, body, _ := c.post("/settings", form); !strings.Contains(body, "Mahngebühr „3. Mahnung“ ist ungültig") {
		t.Errorf("negative Gebühr: %s", flashOf(body))
	}
	form.Set("dunning_fee_3", "5")
	c.post("/settings", form)
	set, _ = st.Settings()
	if set.DunningDays != 10 || set.DunningFees != [4]int64{0, 0, 250, 500} || set.DunningTexts[1] != "Offen: {offen}" ||
		set.DunningTexts[0] != store.DefaultDunningTexts[0] {
		t.Fatalf("Einstellungen: %d %v %q", set.DunningDays, set.DunningFees, set.DunningTexts[1])
	}

	// überfällige Rechnung (fällig 15.03.2026), teilweise bezahlt: offen 256,96
	newInvoice(t, c, url.Values{"issue_date": {"2026-03-01"}})
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	c.get("/invoices/1")
	c.post("/invoices/1/paid", url.Values{"paid": {"1"}, "paid_at": {"2026-03-10"}, "amount": {"100,00"}})
	inv, _ := st.Invoice(1)
	if inv.DueDate != "2026-03-15" || inv.OpenCents() != 25696 {
		t.Fatalf("Rechnung fällig %s offen %d", inv.DueDate, inv.OpenCents())
	}

	_, body := c.get("/dunning")
	if !strings.Contains(body, inv.Number) || !strings.Contains(body, "Zahlungserinnerung erstellen") || !strings.Contains(body, "256,96 €") {
		t.Fatalf("Übersicht:\n%s", body)
	}
	// Erinnerung aus der Übersicht
	_, body, path := c.post("/invoices/1/dunnings", url.Values{"back": {"dunning"}, "level": {"0"}, "issue_date": {"2026-03-20"}})
	if path != "/dunning" || !strings.Contains(body, "Zahlungserinnerung zu "+inv.Number+" erstellt (256,96 € bis 30.03.2026)") {
		t.Errorf("Erinnerung: %s %s", path, flashOf(body))
	}
	// gleiche Stufe noch einmal: abgelehnt, nichts angelegt
	_, body, _ = c.post("/invoices/1/dunnings", url.Values{"level": {"0"}, "issue_date": {"2026-03-21"}})
	if !strings.Contains(body, "Nicht erstellt") {
		t.Errorf("doppelt: %s", flashOf(body))
	}
	// 2. Mahnung von der Rechnungsseite (1. übersprungen): Gebühr 2,50 → 259,46
	_, body = c.get("/invoices/1")
	if !strings.Contains(body, "Mahnschreiben erstellen") || !strings.Contains(body, "2. Mahnung (Gebühr 2,50 €)") {
		t.Errorf("Rechnungsseite ohne Mahnformular")
	}
	_, body, _ = c.post("/invoices/1/dunnings", url.Values{"level": {"2"}, "issue_date": {"2026-04-05"}})
	if !strings.Contains(body, "259,46 €") {
		t.Errorf("2. Mahnung: %s", flashOf(body))
	}
	ds, _ := st.Dunnings(1)
	if len(ds) != 2 || ds[1].Text != "Gesamt 259,46 €" || ds[1].DueDate != "2026-04-15" {
		t.Fatalf("Mahnungen: %+v", ds)
	}

	// PDF
	resp, err := c.c.Get(fmt.Sprintf("%s/dunnings/%d/pdf?download=1", c.base, ds[1].ID))
	if err != nil {
		t.Fatal(err)
	}
	pdf, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.HasPrefix(pdf, []byte("%PDF")) ||
		resp.Header.Get("Content-Disposition") != `attachment; filename="2-Mahnung-`+inv.Number+`.pdf"` {
		t.Errorf("PDF: %d %q", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}

	// Versand mit beiden PDFs
	_, body = c.get("/invoices/1")
	if !strings.Contains(body, "Bitte 259,46 € bis 15.04.2026 zahlen. Test GmbH") {
		t.Errorf("Mailtext nicht vorbelegt")
	}
	_, body, _ = c.post(fmt.Sprintf("/dunnings/%d/send", ds[1].ID), url.Values{"to": {"buchhaltung@kunde.example"}, "subject": {"2. Mahnung " + inv.Number}, "body": {"Text"}})
	if !strings.Contains(body, "2. Mahnung an buchhaltung@kunde.example versendet") {
		t.Errorf("Versand: %s", flashOf(body))
	}
	if l, _ := st.EmailLogs(inv.ID); len(l) == 0 || l[0].DocKind != "dunning" || l[0].DunningID != ds[1].ID {
		t.Errorf("Protokoll der Mahnung: %+v", l)
	}
	select {
	case m := <-mails:
		for _, want := range []string{"To: buchhaltung@kunde.example", "2-Mahnung-" + inv.Number + ".pdf", inv.Number + ".pdf"} {
			if !strings.Contains(m, want) {
				t.Errorf("Mail ohne %q", want)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("keine Mail versendet")
	}
	if d, _ := st.Dunning(ds[1].ID); d.SentAt == "" {
		t.Error("Versand nicht vermerkt")
	}
	_, body = c.get("/dunning")
	if !strings.Contains(body, "Frist läuft") && !strings.Contains(body, "3. Mahnung erstellen") {
		t.Errorf("Übersicht nach 2. Mahnung")
	}

	// Sicherheit: falsches CSRF-Token, ohne Anmeldung
	if code, _, _ := c.post("/invoices/1/dunnings", url.Values{"csrf": {"falsch"}, "level": {"3"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	for _, p := range []string{"/dunning", fmt.Sprintf("/dunnings/%d/pdf", ds[0].ID)} {
		resp, err := anon.Get(c.base + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Request.URL.Path != "/login" || bytes.HasPrefix(b, []byte("%PDF")) {
			t.Errorf("%s ohne Anmeldung erreichbar: %s", p, resp.Request.URL.Path)
		}
	}
	if ds, _ := st.Dunnings(1); len(ds) != 2 {
		t.Errorf("Mahnungen nach Angriffen: %d", len(ds))
	}

	// bezahlt → keine Mahnung mehr möglich, Übersicht leer
	c.get("/invoices/1")
	c.post("/invoices/1/paid", url.Values{"paid": {"1"}, "paid_at": {"2026-04-20"}})
	_, body = c.get("/dunning")
	if !strings.Contains(body, "Keine überfälligen Rechnungen") {
		t.Error("bezahlte Rechnung noch in der Übersicht")
	}
	_, body, _ = c.post("/invoices/1/dunnings", url.Values{"level": {"3"}, "issue_date": {"2026-04-21"}})
	if !strings.Contains(body, "nicht mehr offen") {
		t.Errorf("bezahlte Rechnung gemahnt: %s", flashOf(body))
	}
}
