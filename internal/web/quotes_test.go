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

// Angebote über die Oberfläche (Kleinunternehmer): Entwurf, Vorschau, ausstellen, versenden, Status,
// Rechnung daraus, Kopie, CSV, Sicherheit.
func TestFlowQuotes(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	login(t, c)
	c.post("/customers", url.Values{"name": {"=HYPERLINK(\"x\") AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}, "email": {"einkauf@kunde.example"}})

	// Entwurf: 3 × 99,99 = 299,97, Kleinunternehmer ohne USt.
	c.get("/quotes/new?customer=1")
	form := url.Values{"customer_id": {"1"}, "issue_date": {"2026-12-07"}, "subject": {"Relaunch"},
		"intro": {"Hallo"}, "closing": {"Gilt bis {gueltig}."},
		"item_desc": {"Konzeption"}, "item_qty": {"3"}, "item_unit": {"Std."}, "item_price": {"99,99"}, "item_rate": {"19"}}
	// ungültig: gültig vor Datum → nichts gespeichert
	bad := url.Values{}
	for k, v := range form {
		bad[k] = v
	}
	bad.Set("valid_until", "2026-12-01")
	if _, body, _ := c.post("/quotes", bad); !strings.Contains(body, "liegt vor dem Angebotsdatum") {
		t.Errorf("Validierung: %s", flashOf(body))
	}
	if list, _ := st.Quotes(store.QuoteFilter{}); len(list) != 0 {
		t.Fatalf("ungültiges Angebot gespeichert")
	}
	_, _, path := c.post("/quotes", form)
	q, err := st.Quote(1)
	if path != "/quotes/1" || err != nil || q.GrossCents != 29997 || q.TaxCents != 0 || q.Items[0].RateBP != 0 || q.Status != "draft" {
		t.Fatalf("Entwurf %s: %v %+v", path, err, q)
	}
	resp, _ := c.c.Get(c.base + "/quotes/1/pdf")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.HasPrefix(b, []byte("%PDF")) {
		t.Errorf("Vorschau: %d", resp.StatusCode)
	}
	// keine Rechnung aus einem Entwurf
	c.get("/quotes/1")
	if _, body, _ := c.post("/quotes/1/invoice", nil); !strings.Contains(body, "noch ein Entwurf") {
		t.Errorf("Entwurf berechnet: %s", flashOf(body))
	}

	// ausstellen: Nummer, Gültigkeit +30 Tage über den Jahreswechsel
	_, body, _ := c.post("/quotes/1/issue", nil)
	if !strings.Contains(body, "Angebot AN-2026-0001 ausgestellt (gültig bis 06.01.2027)") {
		t.Fatalf("Ausstellen: %s", flashOf(body))
	}
	if !strings.Contains(body, "In Rechnung umwandeln") || !strings.Contains(body, "Angebot AN-2026-0001 vom 07.12.2026 über 299,97 €. Es gilt bis zum 06.01.2027.") {
		t.Errorf("Detailseite ohne Aktionen oder Mailtext")
	}
	if _, body, _ := c.post("/quotes/1", form); !strings.Contains(body, "schon ausgestellt") {
		t.Errorf("ausgestelltes geändert: %.200s", flashOf(body))
	}

	// versenden
	c.get("/quotes/1")
	_, body, _ = c.post("/quotes/1/send", url.Values{"to": {"einkauf@kunde.example"}, "subject": {"Angebot AN-2026-0001"}, "body": {"Text"}})
	if !strings.Contains(body, "versendet") {
		t.Errorf("Versand: %s", flashOf(body))
	}
	if l, _ := st.QuoteEmailLogs(1); len(l) != 1 || l[0].DocKind != "quote" || l[0].Attachments != "AN-2026-0001.pdf" || l[0].DocNumber != "AN-2026-0001" ||
		!strings.Contains(body, "Anhänge: AN-2026-0001.pdf") {
		t.Errorf("Protokoll des Angebots: %+v", l)
	}
	select {
	case m := <-mails:
		if !strings.Contains(m, "To: einkauf@kunde.example") || !strings.Contains(m, "AN-2026-0001.pdf") {
			t.Errorf("Mail: %.400s", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("keine Mail")
	}

	// angenommen → Rechnung
	c.post("/quotes/1/status", url.Values{"status": {"accepted"}})
	if q, _ := st.Quote(1); q.Status != "accepted" || q.SentAt == "" {
		t.Errorf("Status: %s %q", q.Status, q.SentAt)
	}
	if _, body, _ := c.post("/quotes/1/status", url.Values{"status": {"invoiced"}}); !strings.Contains(body, "Unbekannter Status") {
		t.Errorf("Status von Hand: %s", flashOf(body))
	}
	_, body, path = c.post("/quotes/1/invoice", nil)
	q, _ = st.Quote(1)
	if q.Status != "invoiced" || q.InvoiceID == 0 || path != fmt.Sprintf("/invoices/%d", q.InvoiceID) || !strings.Contains(body, "Rechnungsentwurf aus dem Angebot") {
		t.Fatalf("Umwandlung: %s %d %s", q.Status, q.InvoiceID, path)
	}
	inv, _ := st.Invoice(q.InvoiceID)
	if !inv.IsDraft() || inv.GrossCents != 29997 || inv.Subject != "Relaunch" || inv.Closing != set.ClosingText {
		t.Errorf("Rechnungsentwurf: %+v", inv)
	}
	c.post(fmt.Sprintf("/invoices/%d/finalize", inv.ID), nil)
	_, body = c.get(fmt.Sprintf("/invoices/%d", inv.ID))
	if !strings.Contains(body, `href="/quotes/1">AN-2026-0001</a>`) {
		t.Error("Rechnung ohne Verweis auf das Angebot")
	}
	_, body = c.get("/quotes/1")
	if !strings.Contains(body, "RE-"+store.Today()[:4]+"-0001") || strings.Contains(body, "In Rechnung umwandeln") {
		t.Error("Angebot ohne Rechnungsnummer oder noch umwandelbar")
	}

	// Kopie als neuer Entwurf
	_, _, path = c.post("/quotes/1/copy", nil)
	if cp, err := st.Quote(2); path != "/quotes/2" || err != nil || cp.Status != "draft" || cp.Number != "" || len(cp.Items) != 1 || cp.GrossCents != 29997 {
		t.Errorf("Kopie %s: %v %+v", path, err, cp)
	}

	// Liste und CSV (Formel im Kundennamen wird entschärft)
	_, body = c.get("/quotes?status=invoiced")
	if !strings.Contains(body, "AN-2026-0001") || strings.Contains(body, "Entwurf #2") {
		t.Errorf("Liste berechnet")
	}
	resp, _ = c.c.Get(c.base + "/quotes/export.csv")
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(b, []byte("AN-2026-0001;2026-12-07;2027-01-06;\"'=HYPERLINK(\"\"x\"\") AG\";Relaunch;299,97;0,00;299,97;berechnet;RE-"+store.Today()[:4]+"-0001")) {
		t.Errorf("CSV:\n%s", b)
	}

	// Einstellungen: gleiches Präfix wie Rechnungen wird abgelehnt
	c.get("/settings")
	sf := url.Values{"company_name": {set.CompanyName}, "street": {set.Street}, "zip": {set.Zip}, "city": {set.City}, "country": {"DE"},
		"tax_number": {set.TaxNumber}, "iban": {set.IBAN}, "bic": {set.BIC}, "invoice_prefix": {set.InvoicePrefix}, "small_business": {"1"},
		"number_digits": {"4"}, "payment_days": {"14"}, "customer_prefix": {"K-"}, "quote_prefix": {set.InvoicePrefix}, "quote_days": {"14"}}
	if _, body, _ := c.post("/settings", sf); !strings.Contains(body, "anderes Präfix") {
		t.Errorf("Präfix: %s", flashOf(body))
	}
	sf.Set("quote_prefix", "ANG-{JJJJ}/")
	if _, body, _ := c.post("/settings", sf); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Errorf("Speichern: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.QuotePrefix != "ANG-{JJJJ}/" || s2.QuoteDays != 14 {
		t.Errorf("Einstellungen: %q %d", s2.QuotePrefix, s2.QuoteDays)
	}

	// Sicherheit
	if code, _, _ := c.post("/quotes/2/issue", url.Values{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	for _, p := range []string{"/quotes", "/quotes/1", "/quotes/1/pdf", "/quotes/export.csv"} {
		resp, err := anon.Get(c.base + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Request.URL.Path != "/login" || bytes.Contains(b, []byte("AN-2026")) {
			t.Errorf("%s ohne Anmeldung erreichbar", p)
		}
	}
	if cp, _ := st.Quote(2); cp.Status != "draft" {
		t.Error("Angriff hat ausgestellt")
	}
	// Entwurf löschen, ausgestelltes nicht
	c.get("/quotes/2")
	c.post("/quotes/2/delete", nil)
	if _, err := st.Quote(2); err == nil {
		t.Error("Entwurf nicht gelöscht")
	}
	if _, body, _ := c.post("/quotes/1/delete", nil); !strings.Contains(body, "Nur Entwürfe") {
		t.Errorf("ausgestelltes gelöscht: %s", flashOf(body))
	}
}
