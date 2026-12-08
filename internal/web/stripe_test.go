package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"billbird/internal/mail"
	"billbird/internal/store"
	"billbird/internal/stripe"
)

func unixBerlin(d string, hour int) int64 {
	t, _ := time.ParseInLocation("2006-01-02", d, store.Loc)
	return t.Add(time.Duration(hour) * time.Hour).Unix()
}

type fakeStripe struct {
	txs   []map[string]any
	since []int64 // created[gte] je Abruf
}

func (f *fakeStripe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer rk_test_ok" {
		w.WriteHeader(401)
		return
	}
	// wie Stripe: nur ab created[gte], neueste zuerst, eine Seite
	var gte int64
	fmt.Sscan(r.URL.Query().Get("created[gte]"), &gte)
	f.since = append(f.since, gte)
	var out []map[string]any
	for i := len(f.txs) - 1; i >= 0; i-- {
		if c, _ := f.txs[i]["created"].(int64); c >= gte {
			out = append(out, f.txs[i])
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"has_more": false, "data": out})
}

func charge(id, ch, pi, day string, amount, fee int64, name, country, desc, inv, cur string) map[string]any {
	src := map[string]any{"id": ch, "object": "charge", "amount": amount, "currency": cur, "payment_intent": pi, "description": desc,
		"billing_details": map[string]any{"name": name, "email": strings.ToLower(strings.ReplaceAll(name, " ", ".")) + "@example.com",
			"address": map[string]any{"line1": "Weg 1", "postal_code": "12345", "city": "Musterstadt", "country": country}}}
	if inv != "" {
		src["invoice"] = inv
	}
	return map[string]any{"id": id, "type": "charge", "amount": amount, "fee": fee, "currency": cur, "created": unixBerlin(day, 10), "source": src}
}

// Ein Monat mit Stripe, alle Erwartungswerte von Hand gerechnet (Regelbesteuerung 19 %).
func TestStripeSync(t *testing.T) {
	fake := &fakeStripe{}
	ts := httptest.NewServer(fake)
	defer ts.Close()
	sc, _ := stripe.New("rk_test_ok")
	sc.BaseURL = ts.URL
	st, c := setupWith(t, func(cfg *Config) { cfg.Stripe, cfg.StripeSyncEvery = sc, time.Hour })
	set, _ := st.Settings()
	set.StripeFrom = "2026-03-01"
	st.SaveSettings(set)
	login(t, c)

	// Rechnung, die der eigene Shop schon über die API angelegt hat (pi_2): 50,00 + 9,50
	shop := &store.Invoice{CustName: "Shop Kunde", ExternalRef: "pi_2", Source: "api", IssueDate: "2026-03-03",
		Items: []store.Item{{Description: "Abo", QtyMilli: 1000, PriceCents: 5000, RateBP: 1900}}}
	if err := st.CreateDraft(shop); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Finalize(shop.ID, fakeRenderWeb); err != nil {
		t.Fatal(err)
	}
	// offene Rechnung über genau den Auszahlungsbetrag: darf von der Auszahlung nicht bezahlt werden
	decoy := &store.Invoice{CustName: "Andere AG", CustStreet: "Weg 2", CustZip: "1", CustCity: "X", IssueDate: "2026-03-01", TaxExemptCode: "4-14",
		Items: []store.Item{{Description: "Beratung", QtyMilli: 1000, PriceCents: 10000, RateBP: 0}}}
	st.CreateDraft(decoy)
	decoyFin, _ := st.Finalize(decoy.ID, fakeRenderWeb)

	fake.txs = []map[string]any{
		charge("txn_1", "ch_1", "pi_1", "2026-03-02", 11905, 204, "Erika Muster", "DE", "Jahresabo", "", "eur"),
		charge("txn_2", "ch_2", "pi_2", "2026-03-03", 5950, 108, "Shop Kunde", "DE", "", "", "eur"),
		charge("txn_3", "ch_3", "pi_3", "2026-03-04", 2380, 58, "Billing Kunde", "DE", "", "in_3", "eur"),
		charge("txn_4", "ch_4", "pi_4", "2026-03-05", 1000, 39, "", "DE", "Abo", "", "eur"),
		charge("txn_5", "ch_5", "pi_5", "2026-03-06", 2000, 50, "Max Wien", "AT", "Abo", "", "eur"),
		charge("txn_10", "ch_10", "pi_10", "2026-03-06", 1000, 30, "Ami", "US", "Abo", "", "usd"),
		{"id": "txn_6", "type": "refund", "amount": -11905, "fee": 0, "currency": "eur", "created": unixBerlin("2026-03-10", 9),
			"source": map[string]any{"id": "re_1", "object": "refund", "amount": 11905, "charge": "ch_1"}},
		{"id": "txn_7", "type": "refund", "amount": -1000, "fee": 0, "currency": "eur", "created": unixBerlin("2026-03-11", 9),
			"source": map[string]any{"id": "re_2", "object": "refund", "amount": 1000, "charge": "ch_2"}},
		{"id": "txn_8", "type": "payout", "amount": -10000, "fee": 0, "currency": "eur", "created": unixBerlin("2026-03-11", 9),
			"source": map[string]any{"id": "po_1", "object": "payout", "amount": 10000, "arrival_date": unixBerlin("2026-03-12", 1)}},
		{"id": "txn_9", "type": "stripe_fee", "amount": -500, "fee": 0, "currency": "eur", "created": unixBerlin("2026-04-01", 9),
			"description": "Radar", "source": "fee_1"},
	}
	c.get("/stripe")
	_, body, _ := c.post("/stripe/sync", nil)
	if !strings.Contains(body, "10 neue Stripe-Bewegung(en)") {
		t.Fatalf("Abruf: %s", flashOf(body))
	}
	status := func(id string) *store.StripeTx {
		tx, err := st.StripeTx(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		return tx
	}

	// 1: Rechnung mit Bruttopreis 119,05 → netto 100,04, USt 19,01; bezahlt am 02.03.
	t1 := status("txn_1")
	inv1, _ := st.Invoice(t1.InvoiceID)
	if t1.Status != "done" || inv1 == nil || inv1.ExternalRef != "pi_1" || !inv1.PricesGross || inv1.NetCents != 10004 || inv1.TaxCents != 1901 ||
		inv1.GrossCents != 11905 || inv1.CustName != "Erika Muster" || inv1.CustStreet != "Weg 1" || inv1.Items[0].Description != "Jahresabo" {
		t.Fatalf("txn_1: %+v / %+v", t1, inv1)
	}
	// 6: volle Erstattung → storniert, Erstattung am 10.03.
	inv1, _ = st.Invoice(inv1.ID)
	sto, _ := st.Invoice(inv1.CancelledByID)
	if inv1.Status != "cancelled" || sto == nil || sto.PaidAt != "2026-03-10" || sto.GrossCents != -11905 || status("txn_6").Status != "done" {
		t.Fatalf("Erstattung: %s %+v", inv1.Status, sto)
	}
	// 2: vorhandene Shop-Rechnung bezahlt
	if s2, _ := st.Invoice(shop.ID); s2.Status != "paid" || s2.PaidAt != "2026-03-03" || status("txn_2").InvoiceID != shop.ID {
		t.Errorf("txn_2: %s %s", s2.Status, s2.PaidAt)
	}
	// 3: Stripe-Rechnung → Einnahme-Beleg 23,80 (USt 3,80), zur Prüfung des Steuersatzes
	t3 := status("txn_3")
	rc3, _ := st.Receipt(t3.ReceiptID)
	if t3.Status != "manual" || rc3 == nil || rc3.Kind != "income" || rc3.GrossCents != 2380 || rc3.TaxCents != 380 || rc3.PaidAt != "2026-03-04" {
		t.Errorf("txn_3: %+v %+v", t3, rc3)
	}
	// 4: ohne Namen, 5: Ausland (Entwurf), 10: Fremdwährung, 7: Teilerstattung → prüfen
	for _, id := range []string{"txn_4", "txn_5", "txn_10", "txn_7"} {
		if s := status(id); s.Status != "manual" {
			t.Errorf("%s: %s %s", id, s.Status, s.Note)
		}
	}
	if inv5, _ := st.Invoice(status("txn_5").InvoiceID); inv5 == nil || !inv5.IsDraft() || inv5.CustCountry != "AT" {
		t.Errorf("txn_5: %+v", inv5)
	}
	// Gebühren: März 2,04 + 1,08 + 0,58 + 0,39 + 0,50 = 4,59 (USD-Gebühr nicht), April 5,00
	for month, want := range map[string]int64{"2026-03": 459, "2026-04": 500} {
		rc, err := st.ReceiptByExternalNo("stripe", "stripe-gebuehren-"+month)
		if err != nil || rc.GrossCents != want || rc.TaxCents != 0 || rc.Category != "gebuehren" || rc.Kind != "expense" {
			t.Errorf("Gebühren %s: %v %+v", month, err, rc)
		}
	}
	// 8: Auszahlung offen, bis die Bankbuchung kommt
	if status("txn_8").Status != "open" {
		t.Fatal("Auszahlung nicht offen")
	}
	c.get("/bank")
	upload(t, c, "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n"+
		"12.03.2026;12.03.2026;STRIPE;Auszahlung "+decoyFin.Number+";DE00;100,00;EUR\n")
	t8 := status("txn_8")
	if t8.Status != "done" || t8.BankTxID == 0 {
		t.Fatalf("Auszahlung nicht zugeordnet: %+v", t8)
	}
	if d, _ := st.Invoice(decoyFin.ID); d.Status != "open" {
		t.Error("Auszahlung als Rechnungszahlung verbucht")
	}

	// EÜR März/2026: Einnahmen 59,50 (Shop) + 23,80 (Stripe-Rechnung); 119,05 und Storno heben sich auf.
	// Ausgaben: Gebühren 4,59 + 5,00. Die Auszahlung zählt nicht.
	e, _ := st.EUR("2026", false)
	if e.IncomeTotal != 5950+2380 || e.ExpenseTotal != 959 {
		t.Errorf("EÜR: Einnahmen %d, Ausgaben %d", e.IncomeTotal, e.ExpenseTotal)
	}

	// erneuter Abruf: nichts doppelt
	c.get("/stripe")
	_, body, _ = c.post("/stripe/sync", nil)
	if !strings.Contains(body, "0 neue Stripe-Bewegung(en)") {
		t.Errorf("zweiter Abruf: %s", flashOf(body))
	}
	if e2, _ := st.EUR("2026", false); e2.IncomeTotal != e.IncomeTotal || e2.ExpenseTotal != e.ExpenseTotal {
		t.Error("zweiter Abruf hat Beträge verändert")
	}
	list, _ := st.Invoices(store.InvoiceFilter{})
	if len(list) != 5 { // Shop, Decoy, txn_1, Storno, Entwurf txn_5
		t.Errorf("Rechnungen: %d", len(list))
	}

	// Seite zeigt Prüfliste; abhaken
	_, body = c.get("/stripe")
	if !strings.Contains(body, "Zu prüfen") || !strings.Contains(body, "Teilerstattung") || !strings.Contains(body, "Kunde im Ausland") {
		t.Error("Prüfliste fehlt")
	}
	c.post("/stripe/tx/txn_7/done", url.Values{"note": {"Gutschrift von Hand"}})
	if s := status("txn_7"); s.Status != "done" || !strings.Contains(s.Note, "Gutschrift von Hand") {
		t.Errorf("abhaken: %+v", s)
	}
	if code, _, _ := c.post("/stripe/tx/txn_7/done", nil); code != 400 {
		t.Errorf("doppelt abhaken: %d", code)
	}
	// Bankbuchung lösen → Auszahlung wieder offen
	c.get("/bank")
	c.post(fmt.Sprintf("/bank/%d/status", t8.BankTxID), url.Values{"status": {"new"}})
	if status("txn_8").Status != "open" {
		t.Error("Auszahlung nach Lösen nicht wieder offen")
	}
}

func TestStripeNotConfigured(t *testing.T) {
	_, c := setup(t)
	login(t, c)
	if _, body := c.get("/stripe"); !strings.Contains(body, "ERP_STRIPE_KEY") {
		t.Error("Einrichtungshinweis fehlt")
	}
	_, body, _ := c.post("/stripe/sync", nil)
	if !strings.Contains(body, "nicht eingerichtet") {
		t.Errorf("Abruf ohne Einrichtung: %s", flashOf(body))
	}
}

func flashOf(body string) string {
	if i := strings.Index(body, `class="flash`); i >= 0 {
		return body[i:min(len(body), i+400)]
	}
	return "(keine Meldung)"
}

func fakeRenderWeb(inv *store.Invoice, s store.Settings) ([]byte, []byte, error) {
	return []byte("%PDF-test"), []byte("<xml/>"), nil
}

func TestStripeSmallBusiness(t *testing.T) {
	fake := &fakeStripe{}
	ts := httptest.NewServer(fake)
	defer ts.Close()
	sc, _ := stripe.New("rk_test_ok")
	sc.BaseURL = ts.URL
	st, c := setupWith(t, func(cfg *Config) { cfg.Stripe, cfg.StripeSyncEvery = sc, time.Hour })
	set, _ := st.Settings()
	set.SmallBusiness, set.StripeFrom, set.StripeItemText = true, "2026-01-01", "Abonnement laut Bestellung"
	st.SaveSettings(set)
	login(t, c)
	fake.txs = []map[string]any{
		charge("txn_1", "ch_1", "pi_1", "2026-05-02", 999, 39, "Erika Muster", "DE", "", "", "eur"),
		charge("txn_2", "ch_2", "pi_2", "2026-05-03", 2380, 58, "Billing Kunde", "DE", "", "in_2", "eur"),
		{"id": "txn_3", "type": "refund", "amount": -2380, "fee": 0, "currency": "eur", "created": unixBerlin("2026-05-20", 9),
			"source": map[string]any{"id": "re_3", "object": "refund", "amount": 2380, "charge": "ch_2"}},
		{"id": "txn_4", "type": "refund", "amount": -500, "fee": 0, "currency": "eur", "created": unixBerlin("2026-05-21", 9),
			"source": map[string]any{"id": "re_4", "object": "refund", "amount": 500, "charge": "ch_alt"}},
		{"id": "txn_5", "type": "adjustment", "amount": -1500, "fee": 1500, "currency": "eur", "created": unixBerlin("2026-05-22", 9),
			"description": "Chargeback", "source": "du_1"},
	}
	if !c.srv().stripeDue() {
		t.Error("erster Abruf nicht fällig")
	}
	// Einstellungen: nur passende Kategorien werden übernommen
	c.get("/stripe")
	c.post("/stripe/settings", url.Values{"stripe_from": {"2026-01-01"}, "stripe_item_text": {"Abonnement laut Bestellung"},
		"stripe_category": {"software"}, "stripe_fee_category": {"ust_zahlung"}})
	if s2, _ := st.Settings(); s2.StripeItemText != "Abonnement laut Bestellung" || s2.StripeCategory != "" || s2.StripeFeeCategory != "" || s2.StripeDraftOnly {
		t.Errorf("Einstellungen: %+v", s2)
	}
	c.get("/stripe")
	c.post("/stripe/sync", nil)
	if c.srv().stripeDue() {
		t.Error("direkt nach dem Abruf schon wieder fällig")
	}
	t1, _ := st.StripeTx("txn_1")
	inv, _ := st.Invoice(t1.InvoiceID)
	if t1.Status != "done" || inv == nil || inv.IsDraft() || !inv.SmallBusiness || inv.PricesGross || inv.TaxCents != 0 || inv.GrossCents != 999 ||
		inv.Items[0].Description != "Abonnement laut Bestellung" || inv.Status != "paid" {
		t.Fatalf("Kleinunternehmer-Rechnung: %+v %+v", t1, inv)
	}
	t2, _ := st.StripeTx("txn_2")
	rc, _ := st.Receipt(t2.ReceiptID)
	if t2.Status != "done" || rc == nil || rc.TaxCents != 0 || rc.GrossCents != 2380 {
		t.Fatalf("Stripe-Rechnung: %+v %+v", t2, rc)
	}
	// Erstattung zur Stripe-Rechnung: negative Einnahme; unbekannte Zahlung und Rückbuchung: prüfen
	t3, _ := st.StripeTx("txn_3")
	if rc3, _ := st.Receipt(t3.ReceiptID); t3.Status != "done" || rc3 == nil || rc3.GrossCents != -2380 || rc3.PaidAt != "2026-05-20" {
		t.Errorf("Erstattung Stripe-Rechnung: %+v", t3)
	}
	for _, id := range []string{"txn_4", "txn_5"} {
		if x, _ := st.StripeTx(id); x.Status != "manual" {
			t.Errorf("%s: %s", id, x.Status)
		}
	}
	// Einnahmen 9,99 + 23,80 − 23,80; Gebühren 0,39 + 0,58 + 15,00 (Rückbuchungsgebühr)
	e, _ := st.EUR("2026", true)
	if e.IncomeTotal != 999 || e.ExpenseTotal != 39+58+1500 {
		t.Errorf("EÜR %d / %d", e.IncomeTotal, e.ExpenseTotal)
	}
}

// Zahlung im eigenen Produkt → Stripe benachrichtigt → Billbird ruft ab, legt die
// Rechnung an und schickt sie dem Kunden.
func TestStripeWebhook(t *testing.T) {
	fake := &fakeStripe{}
	ts := httptest.NewServer(fake)
	defer ts.Close()
	sc, _ := stripe.New("rk_test_ok")
	sc.BaseURL = ts.URL
	port, mails := fakeSMTP(t)
	const secret = "whsec_testgeheimnis"
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Stripe, cfg.StripeSyncEvery, cfg.StripeWebhook = sc, time.Hour, secret
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	set, _ := st.Settings()
	set.StripeFrom, set.StripeSendMail = "2026-01-01", true
	st.SaveSettings(set)
	srv := c.srv()
	srv.stripeKickDelay, srv.stripeRetry = 10*time.Millisecond, 10*time.Millisecond

	send := func(body, sig string) int {
		req, _ := http.NewRequest("POST", c.base+"/stripe/webhook", strings.NewReader(body))
		if sig != "" {
			req.Header.Set("Stripe-Signature", sig)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	ev := `{"id":"evt_1","type":"charge.succeeded","livemode":false,"data":{"object":{"amount":999999}}}`
	// ohne bzw. mit falscher Signatur: abgelehnt, nichts angestoßen
	if code := send(ev, ""); code != 400 {
		t.Errorf("ohne Signatur: %d", code)
	}
	if code := send(ev, stripe.SignWebhook([]byte(ev), "whsec_falsch", time.Now())); code != 400 {
		t.Errorf("falsche Signatur: %d", code)
	}
	if code := send(ev, stripe.SignWebhook([]byte(ev), secret, time.Now().Add(-10*time.Minute))); code != 400 {
		t.Errorf("alte Signatur: %d", code)
	}
	// Live-Benachrichtigung bei Test-Schlüssel: angenommen, aber ignoriert
	live := `{"id":"evt_0","type":"charge.succeeded","livemode":true}`
	if code := send(live, stripe.SignWebhook([]byte(live), secret, time.Now())); code != 200 {
		t.Errorf("livemode: %d", code)
	}
	if len(srv.stripeKick) != 0 {
		t.Fatal("ungültige Benachrichtigung hat einen Abruf angestoßen")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.StartJobs(ctx)
	noMail := charge("txn_2", "ch_2", "pi_2", "2026-06-02", 500, 25, "Ohne Mail", "DE", "Abo", "", "eur")
	delete(noMail["source"].(map[string]any)["billing_details"].(map[string]any), "email")
	fake.txs = []map[string]any{
		charge("txn_1", "ch_1", "pi_1", "2026-06-01", 11905, 204, "Erika Muster", "DE", "Jahresabo", "", "eur"),
		noMail,
	}
	if code := send(ev, stripe.SignWebhook([]byte(ev), secret, time.Now())); code != 200 {
		t.Fatalf("gültige Signatur: %d", code)
	}
	// Inhalt der Benachrichtigung (999.999) wird nicht verwendet, sondern der Abruf
	select {
	case m := <-mails:
		if !strings.Contains(m, "erika.muster@example.com") || !strings.Contains(m, ".pdf") || !strings.Contains(m, ".xml") {
			t.Errorf("E-Mail: %.300s", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("keine E-Mail verschickt")
	}
	var t1, t2 *store.StripeTx
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		t1, _ = st.StripeTx("txn_1")
		t2, _ = st.StripeTx("txn_2")
		if t1 != nil && t2 != nil && strings.Contains(t1.Note, "versendet") && strings.Contains(t2.Note, "nicht versendet") {
			break
		}
	}
	inv, _ := st.Invoice(t1.InvoiceID)
	if t1.Status != "done" || inv == nil || inv.GrossCents != 11905 || inv.SentAt == "" || !strings.Contains(t1.Note, "per E-Mail versendet") {
		t.Errorf("txn_1: %+v %+v", t1, inv)
	}
	if t2.Status != "manual" || !strings.Contains(t2.Note, "keine E-Mail-Adresse") {
		t.Errorf("txn_2: %+v", t2)
	}
	if state, _ := st.StripeState(); state.LastWebhookType != "charge.succeeded" || state.LastWebhookAt == "" {
		t.Errorf("Webhook nicht vermerkt: %+v", state)
	}
	// dieselbe Benachrichtigung noch einmal (Stripe wiederholt bei Zeitüberschreitung): nichts doppelt
	send(ev, stripe.SignWebhook([]byte(ev), secret, time.Now()))
	time.Sleep(200 * time.Millisecond)
	select {
	case <-mails:
		t.Error("Rechnung doppelt verschickt")
	default:
	}
	if list, _ := st.Invoices(store.InvoiceFilter{}); len(list) != 2 {
		t.Errorf("Rechnungen: %d", len(list))
	}
	login(t, c)
	if _, body := c.get("/stripe"); !strings.Contains(body, "/stripe/webhook") || !strings.Contains(body, "charge.succeeded") {
		t.Error("Webhook-Status fehlt auf der Seite")
	}
}

func TestStripeWebhookNotConfigured(t *testing.T) {
	_, c := setup(t)
	resp, err := http.Post(c.base+"/stripe/webhook", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("ohne Einrichtung: %d", resp.StatusCode)
	}
}

// Gebührenbelege mehrerer Monate aus einem Abruf bekommen ihre Nummern in zeitlicher Reihenfolge
// (früher zufällig, weil die Monate aus einer Map kamen). Go verdreht kleine Maps nur, deshalb vier Durchläufe
// mit je sechs Monaten: zufällig richtig wäre das nur mit (1/6)^4.
func TestStripeFeeReceiptsInOrder(t *testing.T) {
	for run := 0; run < 4; run++ {
		stripeFeeOrderRun(t)
	}
}

func stripeFeeOrderRun(t *testing.T) {
	t.Helper()
	fake := &fakeStripe{}
	ts := httptest.NewServer(fake)
	defer ts.Close()
	sc, _ := stripe.New("rk_test_ok")
	sc.BaseURL = ts.URL
	st, c := setupWith(t, func(cfg *Config) { cfg.Stripe, cfg.StripeSyncEvery = sc, time.Hour })
	set, _ := st.Settings()
	set.SmallBusiness, set.StripeFrom = true, "2026-01-01"
	st.SaveSettings(set)
	login(t, c)
	for i, m := range []string{"01", "02", "03", "04", "05", "06"} {
		fake.txs = append(fake.txs, map[string]any{"id": "txn_f" + m, "type": "stripe_fee", "amount": -int64(i + 1), "fee": 0,
			"currency": "eur", "created": unixBerlin("2026-"+m+"-15", 9), "description": "Billing - Usage Fee", "source": nil})
	}
	c.get("/stripe")
	c.post("/stripe/sync", nil)
	list, _ := st.Receipts(store.ReceiptFilter{Kind: "expense"})
	if len(list) != 6 {
		t.Fatalf("Gebührenbelege: %d", len(list))
	}
	byDate := map[string]string{}
	for _, r := range list {
		byDate[r.Date] = r.Number
	}
	prev := ""
	for i, m := range []string{"01", "02", "03", "04", "05", "06"} {
		no := byDate["2026-"+m+"-15"]
		if no == "" || no <= prev {
			t.Fatalf("Monat %s: Nummer %q nach %q (nicht aufsteigend): %v", m, no, prev, byDate)
		}
		prev = no
		if r, _ := st.Receipts(store.ReceiptFilter{Kind: "expense", Q: no}); len(r) != 1 || r[0].GrossCents != int64(i+1) {
			t.Errorf("Monat %s: Betrag falsch", m)
		}
	}
}

// Negatives Stripe-Guthaben: Stripe zieht den Betrag vom Bankkonto ein (Auszahlung mit negativem Betrag).
// Die Abbuchung auf dem Konto wird ihr zugeordnet – Geldtransit, keine Ausgabe.
func TestStripeNegativePayoutDebit(t *testing.T) {
	fake := &fakeStripe{}
	ts := httptest.NewServer(fake)
	defer ts.Close()
	sc, _ := stripe.New("rk_test_ok")
	sc.BaseURL = ts.URL
	st, c := setupWith(t, func(cfg *Config) { cfg.Stripe, cfg.StripeSyncEvery = sc, time.Hour })
	set, _ := st.Settings()
	set.SmallBusiness, set.StripeFrom = true, "2026-01-01"
	st.SaveSettings(set)
	login(t, c)
	// Zahlung 2,69 (Gebühr 0,33), volle Erstattung 2,69 → Guthaben −0,33 → Stripe zieht 0,33 ein
	fake.txs = []map[string]any{
		charge("txn_c", "ch_c", "pi_c", "2026-12-06", 269, 33, "Erika Muster", "DE", "Abo", "in_c", "eur"),
		{"id": "txn_r", "type": "refund", "amount": -269, "fee": 0, "currency": "eur", "created": unixBerlin("2026-12-06", 12),
			"source": map[string]any{"id": "re_c", "object": "refund", "amount": 269, "charge": "ch_c"}},
		{"id": "txn_d", "type": "payout", "amount": 33, "fee": 0, "currency": "eur", "created": unixBerlin("2026-12-20", 9),
			"source": map[string]any{"id": "po_d", "object": "payout", "amount": -33, "arrival_date": unixBerlin("2026-12-22", 1)}},
	}
	c.get("/stripe")
	c.post("/stripe/sync", nil)
	if d, _ := st.StripeTx("txn_d"); d.Status != "open" || !strings.Contains(d.Note, "Abbuchung") {
		t.Fatalf("Abbuchung vor der Bankbuchung: %+v", d)
	}
	// Lockvogel mit gleichem Betrag, aber ohne „Stripe“ im Text
	upload(t, c, "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n"+
		"21.12.2026;21.12.2026;Kiosk;Zeitung;DE00;-0,33;EUR\n"+
		"22.12.2026;22.12.2026;STRIPE;STRIPE;NL00;-0,33;EUR\n")
	d, _ := st.StripeTx("txn_d")
	if d.Status != "done" || d.BankTxID == 0 {
		t.Fatalf("Abbuchung nicht zugeordnet: %+v", d)
	}
	bt, _ := st.Transaction(d.BankTxID)
	if bt.AmountCents != -33 || bt.Counterparty != "STRIPE" || bt.Status != "matched" || bt.ReceiptID != 0 || !strings.Contains(bt.Note, "keine Ausgabe") {
		t.Errorf("Bankbuchung: %+v", bt)
	}
	if open, _ := st.FindTransactions(store.TxFilter{Status: "new"}); len(open) != 1 || open[0].Counterparty != "Kiosk" {
		t.Errorf("offen sollte nur der Kiosk sein: %+v", open)
	}
	// EÜR: Einnahmen 2,69 − 2,69 = 0; Ausgaben nur die Gebühr 0,33 – die Abbuchung zählt nicht
	if e, _ := st.EUR("2026", true); e.IncomeTotal != 0 || e.ExpenseTotal != 33 {
		t.Errorf("EÜR %d / %d", e.IncomeTotal, e.ExpenseTotal)
	}
}

func stripeSetup(t *testing.T, mod func(*Config)) (*fakeStripe, *store.Store, *client) {
	t.Helper()
	fake := &fakeStripe{}
	ts := httptest.NewServer(fake)
	t.Cleanup(ts.Close)
	sc, _ := stripe.New("rk_test_ok")
	sc.BaseURL = ts.URL
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Stripe, cfg.StripeSyncEvery = sc, time.Hour
		if mod != nil {
			mod(cfg)
		}
	})
	return fake, st, c
}

func payoutTx(id, day string, amount int64) map[string]any {
	return map[string]any{"id": id, "type": "payout", "amount": -amount, "fee": 0, "currency": "eur", "created": unixBerlin(day, 9),
		"source": map[string]any{"id": "po_" + id, "object": "payout", "amount": amount, "arrival_date": unixBerlin(day, 9)}}
}

// Auszahlung von Hand zuordnen, wenn die automatische Zuordnung nicht greift (hier: 20 Tage Abstand).
func TestStripePayoutManualAssign(t *testing.T) {
	fake, st, c := stripeSetup(t, nil)
	set, _ := st.Settings()
	set.SmallBusiness, set.StripeFrom = true, "2026-01-01"
	st.SaveSettings(set)
	login(t, c)
	fake.txs = []map[string]any{
		charge("txn_c", "ch_c", "pi_c", "2026-02-27", 5000, 120, "Erika Muster", "DE", "Abo", "in_c", "eur"),
		payoutTx("txn_p", "2026-03-01", 4880),
		payoutTx("txn_q", "2026-03-02", 1234), // anderer Betrag
	}
	c.get("/stripe")
	c.post("/stripe/sync", nil)
	upload(t, c, "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n"+
		"21.03.2026;21.03.2026;STRIPE;STRIPE;NL00;48,80;EUR\n"+
		"22.03.2026;22.03.2026;Kunde;Rechnung;DE00;7,77;EUR\n") // kein passender Betrag
	open, _ := st.FindTransactions(store.TxFilter{Status: "new"})
	var bank, other int64
	for _, x := range open {
		if x.Counterparty == "STRIPE" {
			bank = x.ID
		} else {
			other = x.ID
		}
	}
	if bank == 0 || other == 0 {
		t.Fatalf("Bankbuchungen sollten offen sein (20 Tage Abstand): %+v", open)
	}
	// Liste bietet nur Auszahlungen mit genau dem Betrag der Buchung an (auch ohne „Stripe“ im Text)
	_, body := c.get("/bank")
	if !strings.Contains(body, fmt.Sprintf(`action="/bank/%d/stripe-payout"`, bank)) || !strings.Contains(body, `value="txn_p"`) {
		t.Fatal("Bankliste bietet die Stripe-Auszahlung nicht an")
	}
	if strings.Contains(body, `value="txn_q"`) || strings.Contains(body, fmt.Sprintf(`action="/bank/%d/stripe-payout"`, other)) {
		t.Error("Auszahlung mit anderem Betrag oder an fremder Buchung angeboten")
	}
	// ohne CSRF-Token: abgelehnt
	resp, err := c.c.PostForm(c.base+fmt.Sprintf("/bank/%d/stripe-payout", bank), url.Values{"payout": {"txn_p"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("ohne CSRF: %d", resp.StatusCode)
	}
	// falscher Betrag: abgelehnt, nichts geändert
	c.get("/bank")
	_, body, _ = c.post(fmt.Sprintf("/bank/%d/stripe-payout", bank), url.Values{"payout": {"txn_q"}})
	if !strings.Contains(body, "Betrag passt nicht") {
		t.Errorf("falscher Betrag: %s", flashOf(body))
	}
	if q, _ := st.StripeTx("txn_q"); q.Status != "open" {
		t.Error("Auszahlung mit falschem Betrag zugeordnet")
	}
	// richtig
	c.get("/bank")
	c.post(fmt.Sprintf("/bank/%d/stripe-payout", bank), url.Values{"payout": {"txn_p"}})
	p, _ := st.StripeTx("txn_p")
	bt, _ := st.Transaction(bank)
	if p.Status != "done" || p.BankTxID != bank || bt.Status != "matched" || !strings.Contains(bt.Note, "keine Einnahme") {
		t.Fatalf("nicht zugeordnet: %+v / %+v", p, bt)
	}
	// zweites Mal: abgelehnt
	c.get("/bank")
	_, body, _ = c.post(fmt.Sprintf("/bank/%d/stripe-payout", bank), url.Values{"payout": {"txn_p"}})
	if !strings.Contains(body, "schon zugeordnet") {
		t.Errorf("doppelt: %s", flashOf(body))
	}
	// EÜR: nur die Zahlung 50,00 und die Gebühr 1,20, die Auszahlung zählt nicht
	if e, _ := st.EUR("2026", true); e.IncomeTotal != 5000 || e.ExpenseTotal != 120 {
		t.Errorf("EÜR %d / %d", e.IncomeTotal, e.ExpenseTotal)
	}
	// lösen → wieder offen und wieder angeboten
	c.get("/bank")
	c.post(fmt.Sprintf("/bank/%d/status", bank), url.Values{"status": {"new"}})
	if p, _ := st.StripeTx("txn_p"); p.Status != "open" {
		t.Error("nach dem Lösen nicht wieder offen")
	}
}

// „Übernehmen ab“ nach dem ersten Abruf vorverlegt: der nächste Abruf holt den Zeitraum nach – ohne alte
// Rechnungen per E-Mail zu verschicken. Danach wieder nur der kurze Zeitraum.
func TestStripeBackfillEarlierFrom(t *testing.T) {
	port, mails := fakeSMTP(t)
	fake, st, c := stripeSetup(t, func(cfg *Config) {
		cfg.Mail = mail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	set, _ := st.Settings()
	set.SmallBusiness, set.StripeFrom, set.StripeSendMail = true, "2026-11-01", true
	st.SaveSettings(set)
	login(t, c)
	fake.txs = []map[string]any{
		charge("txn_old", "ch_old", "pi_old", "2026-10-10", 1000, 44, "Alt Kunde", "DE", "Abo", "", "eur"),
		payoutTx("txn_pold", "2026-10-12", 956),
		charge("txn_new", "ch_new", "pi_new", "2026-11-10", 2000, 58, "Neu Kunde", "DE", "Abo", "", "eur"),
	}
	c.get("/stripe")
	c.post("/stripe/sync", nil)
	if _, err := st.StripeTx("txn_old"); err == nil {
		t.Fatal("Bewegung vor „Übernehmen ab“ übernommen")
	}
	select {
	case <-mails: // Rechnung zur neuen Zahlung (erster Abruf, wie bisher)
	case <-time.After(5 * time.Second):
		t.Fatal("erste Rechnung nicht verschickt")
	}
	if s, _ := st.StripeState(); s.FetchedFrom != "2026-11-01" {
		t.Errorf("FetchedFrom: %q", s.FetchedFrom)
	}
	// Vorverlegen → Hinweis und Nachholen ab 01.10.
	c.get("/stripe")
	_, body, _ := c.post("/stripe/settings", url.Values{"stripe_from": {"2026-10-01"}, "stripe_send_mail": {"1"}})
	if !strings.Contains(body, "ab 01.10.2026 nachgeholt") {
		t.Errorf("Hinweis fehlt: %s", flashOf(body))
	}
	c.get("/stripe")
	c.post("/stripe/sync", nil)
	old, err := st.StripeTx("txn_old")
	if err != nil || old.Status != "done" || old.InvoiceID == 0 || !strings.Contains(old.Note, "nicht automatisch per E-Mail") {
		t.Fatalf("nachgeholte Zahlung: %+v %v", old, err)
	}
	if inv, _ := st.Invoice(old.InvoiceID); inv == nil || inv.GrossCents != 1000 || inv.PaidAt != "2026-10-10" {
		t.Errorf("nachgeholte Rechnung: %+v", inv)
	}
	if p, _ := st.StripeTx("txn_pold"); p.Type != "payout" || p.Status != "open" {
		t.Errorf("nachgeholte Auszahlung: %+v", p)
	}
	select {
	case m := <-mails:
		t.Errorf("alte Rechnung per E-Mail verschickt: %.80s", m)
	case <-time.After(300 * time.Millisecond):
	}
	if s, _ := st.StripeState(); s.FetchedFrom != "2026-10-01" {
		t.Errorf("FetchedFrom nach dem Nachholen: %q", s.FetchedFrom)
	}
	// EÜR Kleinunternehmer: 10,00 + 20,00 Einnahmen, 0,44 + 0,58 Gebühren
	if e, _ := st.EUR("2026", true); e.IncomeTotal != 3000 || e.ExpenseTotal != 102 {
		t.Errorf("EÜR %d / %d", e.IncomeTotal, e.ExpenseTotal)
	}
	// nächster Abruf: wieder nur ab 3 Tage vor dem letzten Abruf, nichts doppelt
	c.get("/stripe")
	_, body, _ = c.post("/stripe/sync", nil)
	if !strings.Contains(body, "0 neue Stripe-Bewegung(en)") {
		t.Errorf("dritter Abruf: %s", flashOf(body))
	}
	last := fake.since[len(fake.since)-1]
	if since := time.Unix(last, 0); time.Since(since) > 4*24*time.Hour {
		t.Errorf("dritter Abruf holt wieder ab %s", since)
	}
	// später als bisher: kein Nachholen
	c.get("/stripe")
	_, body, _ = c.post("/stripe/settings", url.Values{"stripe_from": {"2026-10-15"}})
	if strings.Contains(body, "nachgeholt") {
		t.Errorf("Hinweis bei späterem Datum: %s", flashOf(body))
	}
}

// Bestehende Installation ohne gemerkten Zeitraum: einmal ab „Übernehmen ab“ holen, danach normal.
func TestStripeBackfillLegacyState(t *testing.T) {
	fake, st, c := stripeSetup(t, nil)
	set, _ := st.Settings()
	set.SmallBusiness, set.StripeFrom = true, "2026-10-01"
	st.SaveSettings(set)
	st.SetStripeState(store.StripeState{LastSyncAt: time.Now().UTC().Format(time.RFC3339)})
	login(t, c)
	fake.txs = []map[string]any{charge("txn_l", "ch_l", "pi_l", "2026-10-10", 1000, 44, "Alt Kunde", "DE", "Abo", "", "eur")}
	c.get("/stripe")
	c.post("/stripe/sync", nil)
	if x, err := st.StripeTx("txn_l"); err != nil || x.Status != "done" {
		t.Fatalf("nicht nachgeholt: %+v %v", x, err)
	}
	if s, _ := st.StripeState(); s.FetchedFrom != "2026-10-01" {
		t.Errorf("FetchedFrom: %q", s.FetchedFrom)
	}
}
