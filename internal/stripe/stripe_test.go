package stripe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewKey(t *testing.T) {
	for _, bad := range []string{"", "pk_live_x", "irgendwas"} {
		if _, err := New(bad); err == nil {
			t.Errorf("%q akzeptiert", bad)
		}
	}
	c, err := New(" rk_live_abc \n")
	if err != nil || !c.Restricted() || !c.Live() {
		t.Fatalf("rk_live: %v", err)
	}
	if c, _ := New("sk_test_abc"); c.Restricted() || c.Live() {
		t.Error("sk_test falsch erkannt")
	}
}

func TestBalanceTransactionsPagingAndErrors(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		// Ohne feste Version gilt die des Stripe-Kontos; ab 2025-03-31 fehlt charge.invoice und
		// Billbird würde zu Stripe-Rechnungen eine zweite Rechnung anlegen.
		if v := r.Header.Get("Stripe-Version"); v != "2025-02-24.acacia" {
			t.Errorf("Stripe-Version %q", v)
		}
		if r.Header.Get("Authorization") != "Bearer rk_test_key" || r.URL.Query().Get("expand[]") != "data.source" || r.URL.Query().Get("created[gte]") != "1767225600" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"Invalid API Key provided"}}`))
			return
		}
		// neueste zuerst, zwei Seiten
		if r.URL.Query().Get("starting_after") == "" {
			w.Write([]byte(`{"has_more":true,"data":[{"id":"txn_3","type":"payout","amount":-100,"created":3,"source":{"id":"po_1","object":"payout","amount":100,"arrival_date":5}},
				{"id":"txn_2","type":"refund","amount":-50,"created":2,"source":{"id":"re_1","object":"refund","amount":50,"charge":"ch_1"}}]}`))
			return
		}
		if r.URL.Query().Get("starting_after") != "txn_2" {
			t.Errorf("starting_after %q", r.URL.Query().Get("starting_after"))
		}
		w.Write([]byte(`{"has_more":false,"data":[{"id":"txn_1","type":"charge","amount":150,"fee":10,"created":1,"source":{"id":"ch_1","object":"charge","amount":150,"billing_details":{"name":"A","address":{"country":"DE"}},"metadata":{"invoice_description":"X"}}}]}`))
	}))
	defer srv.Close()
	c, _ := New("rk_test_key")
	c.BaseURL = srv.URL
	since := time.Unix(1767225600, 0)
	txs, err := c.BalanceTransactions(context.Background(), since)
	if err != nil || len(txs) != 3 || txs[0].ID != "txn_1" || txs[2].ID != "txn_3" || calls != 2 {
		t.Fatalf("%v %d %+v", err, calls, txs)
	}
	ch, ok := txs[0].Charge()
	if !ok || ch.BillingDetails.Name != "A" || ch.Metadata["invoice_description"] != "X" || txs[0].SourceID() != "ch_1" {
		t.Errorf("Charge %+v", ch)
	}
	if _, ok := txs[0].Refund(); ok {
		t.Error("Charge als Refund gelesen")
	}
	if rf, ok := txs[1].Refund(); !ok || rf.Charge != "ch_1" {
		t.Errorf("Refund %+v", rf)
	}
	if p, ok := txs[2].Payout(); !ok || p.ArrivalDate != 5 {
		t.Errorf("Payout %+v", p)
	}
	// nicht erweiterte Quelle (nur ID)
	var bt BalanceTx
	json.Unmarshal([]byte(`{"id":"txn_x","source":"ch_9"}`), &bt)
	if bt.SourceID() != "ch_9" {
		t.Errorf("SourceID %q", bt.SourceID())
	}
	// Fehler ohne Schlüssel im Text
	c2, _ := New("rk_test_falsch")
	c2.BaseURL = srv.URL
	_, err = c2.BalanceTransactions(context.Background(), since)
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "rk_test") {
		t.Errorf("Fehler: %v", err)
	}
}

func TestVerifyWebhook(t *testing.T) {
	const secret = "whsec_test123"
	now := time.Unix(1780000000, 0)
	body := []byte(`{"id":"evt_1","type":"charge.succeeded","livemode":false}`)
	ok := SignWebhook(body, secret, now)
	if ev, err := VerifyWebhook(body, ok, secret, now.Add(time.Minute)); err != nil || ev.ID != "evt_1" || ev.Type != "charge.succeeded" {
		t.Fatalf("gültig: %v %+v", err, ev)
	}
	// Stripe kann bei Schlüsselwechsel mehrere v1 senden
	if _, err := VerifyWebhook(body, "t="+strings.Split(ok, ",")[0][2:]+",v1=00ff,"+strings.Split(ok, ",")[1]+",v0=abc", secret, now); err != nil {
		t.Errorf("mehrere Signaturen: %v", err)
	}
	cases := map[string]func() (string, []byte, string, time.Time){
		"falsches Geheimnis": func() (string, []byte, string, time.Time) { return ok, body, "whsec_anders", now },
		"veränderter Inhalt": func() (string, []byte, string, time.Time) {
			return ok, []byte(`{"id":"evt_2","type":"charge.succeeded","livemode":false}`), secret, now
		},
		"zu alt":           func() (string, []byte, string, time.Time) { return ok, body, secret, now.Add(6 * time.Minute) },
		"aus der Zukunft":  func() (string, []byte, string, time.Time) { return ok, body, secret, now.Add(-6 * time.Minute) },
		"ohne Header":      func() (string, []byte, string, time.Time) { return "", body, secret, now },
		"ohne Signatur":    func() (string, []byte, string, time.Time) { return "t=1780000000", body, secret, now },
		"ohne Geheimnis":   func() (string, []byte, string, time.Time) { return ok, body, "", now },
		"Unsinn im Header": func() (string, []byte, string, time.Time) { return "t=abc,v1=zz", body, secret, now },
	}
	for name, f := range cases {
		h, b, s, n := f()
		if _, err := VerifyWebhook(b, h, s, n); err == nil {
			t.Errorf("%s: akzeptiert", name)
		}
	}
	if _, err := LoadWebhookSecret("geheim", ""); err == nil {
		t.Error("Geheimnis ohne whsec_ akzeptiert")
	}
	if s, err := LoadWebhookSecret(" whsec_x\n", ""); err != nil || s != "whsec_x" {
		t.Errorf("LoadWebhookSecret: %q %v", s, err)
	}
}
