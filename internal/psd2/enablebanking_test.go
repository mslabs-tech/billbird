package psd2

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{AppID: "app-123", Key: key, BaseURL: srv.URL, HTTP: srv.Client()}
}

func TestTokenAndTransactions(t *testing.T) {
	var c *Client
	page := 0
	c = testClient(t, func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		parts := strings.Split(tok, ".")
		if len(parts) != 3 {
			http.Error(w, "jwt", 401)
			return
		}
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if rsa.VerifyPKCS1v15(&c.Key.PublicKey, crypto.SHA256, sum[:], sig) != nil {
			http.Error(w, "sig", 401)
			return
		}
		hdr, _ := base64.RawURLEncoding.DecodeString(parts[0])
		var h map[string]string
		json.Unmarshal(hdr, &h)
		if h["kid"] != "app-123" || h["alg"] != "RS256" {
			http.Error(w, "kid", 401)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/accounts/acc-1/transactions") || r.URL.Query().Get("date_from") != "2026-11-01" {
			http.Error(w, r.URL.String(), 400)
			return
		}
		page++
		if page == 1 {
			w.Write([]byte(`{"transactions":[
				{"entry_reference":"E1","transaction_amount":{"currency":"EUR","amount":"1190.00"},"credit_debit_indicator":"CRDT","status":"BOOK",
				 "booking_date":"2026-11-03","debtor":{"name":"Muster AG"},"debtor_account":{"iban":"DE02 1203 0000 0000 2020 51"},
				 "remittance_information":["RE-2026-0001","Danke"]}],"continuation_key":"next"}`))
			return
		}
		if r.URL.Query().Get("continuation_key") != "next" {
			http.Error(w, "cont", 400)
			return
		}
		w.Write([]byte(`{"transactions":[
			{"transaction_amount":{"currency":"EUR","amount":"29.99"},"credit_debit_indicator":"DBIT","status":"BOOK",
			 "booking_date":"2026-11-04","creditor":{"name":"Hosting AG"},"remittance_information":["Server"]}],"continuation_key":null}`))
	})
	txs, err := c.Transactions(t.Context(), "acc-1", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 2 {
		t.Fatalf("%+v", txs)
	}
	a, b := txs[0], txs[1]
	if a.AmountCents != 119000 || a.Counterparty != "Muster AG" || a.IBAN != "DE02120300000000202051" || a.Purpose != "RE-2026-0001 Danke" || a.Key != "eb:E1" {
		t.Fatalf("%+v", a)
	}
	if b.AmountCents != -2999 || b.Counterparty != "Hosting AG" || b.Key == "" {
		t.Fatalf("%+v", b)
	}
}

func TestAPIError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"code":401,"message":"Session expired","error":"EXPIRED_SESSION"}`))
	})
	_, err := c.Transactions(t.Context(), "x", time.Now())
	ae, ok := err.(*APIError)
	if !ok || !ae.SessionInvalid() {
		t.Fatalf("%v", err)
	}
}
