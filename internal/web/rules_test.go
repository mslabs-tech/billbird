package web

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"billbird/internal/mail"
	"billbird/internal/store"
)

const ruleCSVHead = "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n"

func ruleInvoices(t *testing.T, st *store.Store, customerID int64) []*store.Invoice {
	t.Helper()
	list, err := st.Invoices(store.InvoiceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []*store.Invoice
	for i := len(list) - 1; i >= 0; i-- { // älteste zuerst
		if list[i].Source == "bank" && list[i].CustomerID == customerID {
			inv, err := st.Invoice(list[i].ID)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, inv)
		}
	}
	return out
}

// Dauerauftrag über eine Regel: Leistungszeitraum = Kalendermonat der Buchung (Jahreswechsel,
// Schaltjahr), Rechnung festgeschrieben, bezahlt und per E-Mail versendet; ohne E-Mail-Adresse
// nur ein Hinweis; erneuter Import verschickt nichts doppelt.
func TestRuleMonthlyAutoSend(t *testing.T) {
	port, mails := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Abo Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}, "email": {"abo@kunde.example"}})
	c.post("/customers", url.Values{"name": {"Ohne Mail"}, "street": {"Weg 2"}, "zip": {"10115"}, "city": {"Berlin"}})

	// ohne CSRF-Token: abgelehnt
	if code, _, _ := c.post("/rules", url.Values{"csrf": {"falsch"}, "name": {"X"}, "match_purpose": {"x"}, "customer_id": {"1"}, "description": {"x"}}); code != 403 {
		t.Errorf("falsches CSRF: %d", code)
	}
	// Versand ohne Festschreiben: abgelehnt, nichts gespeichert
	c.get("/rules/new")
	_, body, _ := c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_iban": {"DE44 5001 0517 5407 3249 31"},
		"customer_id": {"1"}, "description": {"Content-Nutzung {monat}"}, "auto_send": {"1"}})
	if !strings.Contains(body, "setzt sofortiges Festschreiben voraus") {
		t.Errorf("Validierung: %s", flashOf(body))
	}
	if rules, _ := st.Rules(); len(rules) != 0 {
		t.Fatalf("ungültige Regel gespeichert")
	}

	c.get("/rules/new")
	c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_iban": {"DE44 5001 0517 5407 3249 31"}, "min": {"20,00"}, "max": {"20,00"},
		"customer_id": {"1"}, "description": {"Content-Nutzung {monat}"}, "unit": {"Monat"}, "service_period": {"month"},
		"auto_finalize": {"1"}, "auto_send": {"1"}})
	c.get("/rules/new")
	c.post("/rules", url.Values{"name": {"Ohne"}, "active": {"1"}, "match_counterparty": {"ohne mail"},
		"customer_id": {"2"}, "description": {"Beitrag"}, "auto_finalize": {"1"}, "auto_send": {"1"}})
	if r, err := st.Rule(1); err != nil || r.ServicePeriod != "month" || !r.AutoSend || !r.AutoFinalize {
		t.Fatalf("Regel: %v %+v", err, r)
	}
	if _, body := c.get("/rules"); !strings.Contains(body, "automatisch, per E-Mail") {
		t.Error("Liste zeigt Versand nicht")
	}

	csv := ruleCSVHead +
		"01.12.2023;01.12.2023;Abo Kunde;Dauerauftrag;DE44500105175407324931;20,00;EUR\n" +
		"02.01.2024;02.01.2024;Abo Kunde;Dauerauftrag;DE44500105175407324931;20,00;EUR\n" +
		"01.02.2024;01.02.2024;Abo Kunde;Dauerauftrag;DE44500105175407324931;20,00;EUR\n" +
		"05.02.2024;05.02.2024;Abo Kunde;Nachzahlung;DE44500105175407324931;25,00;EUR\n" +
		"15.03.2024;15.03.2024;Ohne Mail;Beitrag;DE89370400440532013000;15,00;EUR\n"
	c.get("/bank")
	_, body, _ = c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(csv)})
	flash := flashOf(body)
	if !strings.Contains(flash, "4 Rechnung(en) aus Regeln erzeugt (4 festgeschrieben)") ||
		!strings.Contains(flash, "3 Rechnung(en) per E-Mail versendet") ||
		!strings.Contains(flash, "nicht versendet: keine E-Mail-Adresse des Kunden – bitte von Hand senden") {
		t.Errorf("Meldung: %s", flash)
	}

	invs := ruleInvoices(t, st, 1)
	want := []struct{ from, to, desc string }{
		{"2023-12-01", "2023-12-31", "Content-Nutzung Dezember 2023"},
		{"2024-01-01", "2024-01-31", "Content-Nutzung Januar 2024"},
		{"2024-02-01", "2024-02-29", "Content-Nutzung Februar 2024"},
	}
	if len(invs) != len(want) {
		t.Fatalf("%d Rechnungen statt %d", len(invs), len(want))
	}
	for i, w := range want {
		inv := invs[i]
		if inv.ServiceFrom != w.from || inv.ServiceTo != w.to || inv.Items[0].Description != w.desc ||
			inv.GrossCents != 2000 || inv.TaxCents != 0 || inv.Status != "paid" || inv.SentAt == "" || inv.Number == "" {
			t.Errorf("Rechnung %d: %+v", i, inv)
		}
	}
	_, xml, _ := st.Documents(invs[2].ID)
	if !bytes.Contains(xml, []byte(">20240201<")) || !bytes.Contains(xml, []byte(">20240229<")) {
		t.Errorf("Leistungszeitraum fehlt in der E-Rechnung:\n%s", xml)
	}
	for i := range want {
		select {
		case m := <-mails:
			if !strings.Contains(m, "To: abo@kunde.example") || !strings.Contains(m, invs[i].Number+".pdf") || !strings.Contains(m, invs[i].Number+".xml") {
				t.Errorf("Mail %d: %.400s", i, m)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("Mail %d fehlt", i)
		}
	}

	// ohne E-Mail-Adresse: festgeschrieben und bezahlt, nicht versendet; Leistungsdatum = Buchungstag
	other := ruleInvoices(t, st, 2)
	if len(other) != 1 || other[0].Status != "paid" || other[0].SentAt != "" || other[0].ServiceFrom != "2024-03-15" || other[0].ServiceTo != "" {
		t.Fatalf("ohne Mail: %+v", other)
	}
	// 25 € passt nicht (Betragsgrenze) → bleibt offen
	if txs, _ := st.Transactions("new", 0, 100); len(txs) != 1 || txs[0].AmountCents != 2500 {
		t.Errorf("offene Buchungen: %+v", txs)
	}

	// erneuter Import: keine neuen Rechnungen, keine weitere Mail
	c.get("/bank")
	c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(csv)})
	if n := len(ruleInvoices(t, st, 1)); n != 3 {
		t.Errorf("nach erneutem Import %d Rechnungen", n)
	}
	select {
	case m := <-mails:
		t.Errorf("doppelt versendet: %.200s", m)
	case <-time.After(300 * time.Millisecond):
	}
}

// Ohne eingerichteten Mailversand: Rechnung wird trotzdem festgeschrieben, Hinweis statt Fehler.
func TestRuleAutoSendWithoutMail(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Abo Kunde"}, "email": {"abo@kunde.example"}})
	c.get("/rules/new")
	c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_counterparty": {"abo kunde"}, "customer_id": {"1"},
		"description": {"Abo {monat}"}, "rate": {"19"}, "auto_finalize": {"1"}, "auto_send": {"1"}})
	if _, body := c.get("/rules/1"); !strings.Contains(body, "Mailversand nicht eingerichtet") {
		t.Error("kein Hinweis im Formular")
	}
	c.get("/bank")
	_, body, _ := c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(ruleCSVHead +
		"02.11.2026;02.11.2026;Abo Kunde;Abo;DE44500105175407324931;59,50;EUR\n")})
	if !strings.Contains(flashOf(body), "nicht versendet: E-Mail-Versand ist nicht eingerichtet") {
		t.Errorf("Meldung: %s", flashOf(body))
	}
	invs := ruleInvoices(t, st, 1)
	if len(invs) != 1 || invs[0].Status != "paid" || invs[0].SentAt != "" || invs[0].GrossCents != 5950 || invs[0].NetCents != 5000 ||
		invs[0].ServiceFrom != "2026-11-02" || invs[0].ServiceTo != "" {
		t.Fatalf("Rechnung: %+v", invs)
	}
}

// Entwurf aus einer Regel: Rechnungsdatum ist vorbelegt (Tag des Imports), im Formular sichtbar,
// und bleibt beim Festschreiben erhalten.
func TestRuleDraftIssueDate(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Abo Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.get("/rules/new")
	c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_counterparty": {"abo kunde"}, "customer_id": {"1"},
		"description": {"Abo {monat}"}, "rate": {"19"}, "service_period": {"month"}})
	c.get("/bank")
	c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(ruleCSVHead +
		"02.11.2026;02.11.2026;Abo Kunde;Abo;DE44500105175407324931;59,50;EUR\n")})
	invs := ruleInvoices(t, st, 1)
	today := store.Today()
	if len(invs) != 1 || !invs[0].IsDraft() || invs[0].IssueDate != today || invs[0].PaidAt != "2026-11-02" ||
		invs[0].ServiceFrom != "2026-11-01" || invs[0].ServiceTo != "2026-11-30" {
		t.Fatalf("Entwurf: %+v", invs)
	}
	if _, body := c.get(fmt.Sprintf("/invoices/%d", invs[0].ID)); !strings.Contains(body, `name="issue_date" value="`+today+`"`) {
		t.Error("Rechnungsdatum im Formular nicht vorbelegt")
	}
	c.get(fmt.Sprintf("/invoices/%d", invs[0].ID))
	c.post(fmt.Sprintf("/invoices/%d/finalize", invs[0].ID), nil)
	if inv, _ := st.Invoice(invs[0].ID); inv.IsDraft() || inv.IssueDate != today || inv.Status != "paid" || inv.GrossCents != 5950 {
		t.Fatalf("festgeschrieben: %+v", inv)
	}
}

// Ausbleibender Dauerauftrag: Rhythmus im Formular, Hinweis in der Übersicht, verschwindet bei Zahlung.
func TestRuleMissingPaymentNotice(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Abo Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.get("/rules/new")
	if _, body := c.get("/rules/new"); !strings.Contains(body, `name="grace_days" type="number" min="0" max="60" value="7"`) {
		t.Error("Vorgabe Toleranz fehlt")
	}
	_, body, _ := c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_iban": {"DE44500105175407324931"},
		"customer_id": {"1"}, "description": {"Abo"}, "expect_months": {"4"}, "grace_days": {"7"}})
	if !strings.Contains(body, "erwarteter Rhythmus") {
		t.Errorf("Validierung: %s", flashOf(body))
	}
	c.get("/rules/new")
	c.post("/rules", url.Values{"name": {"Abo"}, "active": {"1"}, "match_iban": {"DE44500105175407324931"},
		"customer_id": {"1"}, "description": {"Abo"}, "expect_months": {"1"}, "grace_days": {"5"}})
	if r, err := st.Rule(1); err != nil || r.ExpectMonths != 1 || r.GraceDays != 5 {
		t.Fatalf("Regel: %v %+v", err, r)
	}
	now := time.Now().In(store.Loc)
	last := now.AddDate(0, -2, 0)
	c.get("/bank")
	c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(ruleCSVHead +
		last.Format("02.01.2006") + ";" + last.Format("02.01.2006") + ";Abo Kunde;Abo;DE44500105175407324931;20,00;EUR\n")})
	_, body = c.get("/")
	if !strings.Contains(body, "Erwartete Zahlung von Abo Kunde (Regel „Abo“) ist ausgeblieben: letzte am "+last.Format("02.01.2006")) ||
		!strings.Contains(body, `href="/rules/1"`) {
		t.Errorf("Hinweis fehlt: %s", body[strings.Index(body, "<main"):][:800])
	}
	// Zahlung heute (anderer Betrag) → Hinweis weg
	c.get("/bank")
	c.multipart("/bank/import", nil, map[string][]byte{"umsaetze.csv": []byte(ruleCSVHead +
		now.Format("02.01.2006") + ";" + now.Format("02.01.2006") + ";Abo Kunde;Abo nachgezahlt;DE44500105175407324931;40,00;EUR\n")})
	if _, body = c.get("/"); strings.Contains(body, "ist ausgeblieben") {
		t.Error("Hinweis nach Zahlung")
	}
}
