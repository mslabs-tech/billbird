package web

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"billbird/internal/mail"
	"billbird/internal/store"
)

var badgeRe = regexp.MustCompile(`class="nav-badge"[^>]*>(\d+)<`)

// badge liefert die Zahl dringender Hinweise im Menü ("" = keine Markierung).
func badge(body string) string {
	if m := badgeRe.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

// Hinweise: entstehen aus dem Stand, verschwinden bei Erledigung; Markierung im Menü auf
// jeder Seite; Versandhinweis von Hand versenden bzw. verwerfen (mit CSRF-Schutz).
func TestNotices(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)

	// ohne Anmeldung keine Übersicht
	if _, _, path := c.getPath("/"); path != "/login" {
		t.Fatalf("ohne Login: %s", path)
	}
	login(t, c)
	if _, body := c.get("/"); strings.Contains(body, `id="hinweise"`) || badge(body) != "" {
		t.Fatalf("leere Datenbank mit Hinweisen: %s", body[strings.Index(body, "<main"):])
	}

	// Regel mit Versand, Kunden ohne E-Mail-Adresse → zwei Hinweise „nicht versendet“
	c.post("/customers", url.Values{"name": {"Abo Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.get("/rules/new")
	c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_counterparty": {"abo kunde"}, "customer_id": {"1"},
		"description": {"Abo {monat}"}, "service_period": {"month"}, "auto_finalize": {"1"}, "auto_send": {"1"}})
	c.get("/bank")
	c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(ruleCSVHead +
		"02.11.2026;02.11.2026;Abo Kunde;Abo;DE44500105175407324931;20,00;EUR\n" +
		"01.12.2026;01.12.2026;Abo Kunde;Abo;DE44500105175407324931;20,00;EUR\n" +
		"03.12.2026;03.12.2026;Unbekannt;Rätsel;DE89370400440532013000;5,00;EUR\n")})
	invs := ruleInvoices(t, st, 1)
	if len(invs) != 2 {
		t.Fatalf("%d Rechnungen", len(invs))
	}
	_, body := c.get("/")
	for _, want := range []string{
		"Rechnung " + invs[0].Number + " an Abo Kunde wurde nicht automatisch versendet: keine E-Mail-Adresse des Kunden.",
		"Rechnung " + invs[1].Number + " an Abo Kunde wurde nicht automatisch versendet",
		"1 Bankbuchung(en) noch nicht zugeordnet.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("fehlt: %q", want)
		}
	}
	if b := badge(body); b != "2" { // Bankbuchung ist nur „zur Kenntnis“
		t.Errorf("Markierung: %q", b)
	}
	if _, other := c.get("/customers"); badge(other) != "2" {
		t.Errorf("Markierung auf anderer Seite: %q", badge(other))
	}

	// Rechnungsseite zeigt den Grund; Verwerfen nur mit gültigem CSRF-Token
	path := fmt.Sprintf("/invoices/%d", invs[0].ID)
	if _, body := c.get(path); !strings.Contains(body, "Automatischer Versand nicht möglich: keine E-Mail-Adresse des Kunden") {
		t.Error("Hinweis auf der Rechnung fehlt")
	}
	if code, _, _ := c.post(path+"/pending/dismiss", url.Values{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("falsches CSRF: %d", code)
	}
	if list, _ := st.PendingSends(); len(list) != 2 {
		t.Fatalf("ohne gültiges Token verworfen")
	}
	c.get(path)
	if _, body, _ := c.post(path+"/pending/dismiss", nil); !strings.Contains(body, "Hinweis als erledigt markiert") {
		t.Errorf("Verwerfen: %s", flashOf(body))
	}

	// zweite Rechnung von Hand senden → Hinweis weg
	path = fmt.Sprintf("/invoices/%d", invs[1].ID)
	c.get(path)
	c.post(path+"/send", url.Values{"to": {"abo@kunde.example"}, "subject": {"Rechnung"}, "body": {"Text"}})
	select {
	case <-mails:
	case <-time.After(5 * time.Second):
		t.Fatal("keine Mail")
	}
	_, body = c.get("/")
	if strings.Contains(body, "nicht automatisch versendet") || badge(body) != "" {
		t.Errorf("Hinweise nach Erledigung: %q", badge(body))
	}

	// überfällige Rechnung (Rechnungsdatum im Oktober, 14 Tage Ziel)
	c.post("/customers", url.Values{"name": {"Spät AG"}, "street": {"Weg 3"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.get("/invoices/new")
	c.post("/invoices", url.Values{"customer_id": {"2"}, "issue_date": {"2026-10-01"}, "due_date": {"2026-10-15"},
		"item_desc": {"Beratung"}, "item_qty": {"1"}, "item_price": {"150"}, "item_rate": {"0"}})
	late := ruleInvoicesAll(t, st, 2)
	c.get(fmt.Sprintf("/invoices/%d", late.ID))
	c.post(fmt.Sprintf("/invoices/%d/finalize", late.ID), nil)
	late, _ = st.Invoice(late.ID)
	// überfällig seit Oktober: Wartezeit (7 Tage) längst verstrichen → Zahlungserinnerung vorgeschlagen
	if _, body = c.get("/"); !strings.Contains(body, "1 Rechnung(en) überfällig, zusammen 150,00 € offen.") || badge(body) != "1" ||
		!strings.Contains(body, "Zahlungserinnerung vorgeschlagen: Rechnung "+late.Number+" an Spät AG, 150,00 € offen") {
		t.Errorf("überfällig/Vorschlag fehlt (%q)", badge(body))
	}
	if _, body = c.get("/dunning"); !strings.Contains(body, "vorgeschlagen</span>") {
		t.Error("Vorschlag im Mahnwesen fehlt")
	}

	// abgelaufene Bankfreigabe: dringend
	st.SaveConnection(&store.BankConnection{Provider: "test", IBAN: "DE02120300000000202051", Status: "expired", State: "s1"})
	if _, body = c.get("/"); !strings.Contains(body, "Die Bankfreigabe für DE02120300000000202051 ist abgelaufen") || badge(body) != "2" {
		t.Errorf("Bankfreigabe fehlt (%q)", badge(body))
	}
	// dringende Hinweise stehen vor den übrigen
	if i, j := strings.Index(body, "Bankfreigabe"), strings.Index(body, "überfällig"); i < 0 || j < 0 || i > j {
		t.Error("Reihenfolge")
	}
}

// Wiederkehrende Rechnung ohne E-Mail-Adresse: Hinweis „nicht versendet“, aber kein zusätzlicher
// Fehler an der Vorlage (sonst stünde dasselbe doppelt in der Übersicht).
func TestNoticesRecurringNotDoubled(t *testing.T) {
	port, _ := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	login(t, c)
	c.post("/customers", url.Values{"name": {"Muster AG"}})
	first := time.Date(time.Now().In(store.Loc).Year(), time.Now().In(store.Loc).Month(), 1, 0, 0, 0, 0, store.Loc)
	c.get("/recurring/new")
	c.post("/recurring", url.Values{"name": {"Wartung"}, "customer_id": {"1"}, "interval_months": {"1"}, "next_date": {first.Format("2006-01-02")},
		"period": {"current"}, "subject": {"Wartung"}, "active": {"1"}, "auto_finalize": {"1"}, "auto_send": {"1"},
		"item_desc": {"Wartung"}, "item_qty": {"1"}, "item_price": {"100"}, "item_rate": {"19"}})
	c.post("/recurring/run", nil)
	if rc, _ := st.Recurring(1); rc.LastError != "" {
		t.Errorf("Fehler an der Vorlage: %q", rc.LastError)
	}
	_, body := c.get("/")
	if n := strings.Count(body, "nicht automatisch versendet: keine E-Mail-Adresse des Kunden"); n != 1 || badge(body) != "1" {
		t.Errorf("Hinweis %d×, Markierung %q", n, badge(body))
	}
}

// Kleinunternehmer über der Grenze: Hinweis mit Kennzeichnung als Hilfe.
func TestNoticesSmallBusinessLimit(t *testing.T) {
	st, c := setup(t)
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Groß AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	today := store.Today()
	c.get("/invoices/new")
	c.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {today}, "item_desc": {"Projekt"}, "item_qty": {"1"},
		"item_price": {"25000,01"}, "item_rate": {"0"}})
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	if _, err := st.AddPayment(1, today, 2500001, 0, "manual", ""); err != nil {
		t.Fatal(err)
	}
	if _, body := c.get("/"); !strings.Contains(body, "Die Kleinunternehmer-Grenze von 25.000,00 € ist überschritten") ||
		!strings.Contains(body, "keine Steuerberatung") {
		t.Error("Grenze nicht gemeldet")
	}
}

// ruleInvoicesAll liefert die (einzige) Rechnung eines Kunden.
func ruleInvoicesAll(t *testing.T, st *store.Store, customerID int64) *store.Invoice {
	t.Helper()
	list, _ := st.Invoices(store.InvoiceFilter{CustomerID: customerID})
	if len(list) != 1 {
		t.Fatalf("%d Rechnungen für Kunde %d", len(list), customerID)
	}
	inv, err := st.Invoice(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return inv
}
