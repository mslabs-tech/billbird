// Package stripe liest die Bewegungen des Stripe-Guthabens (Balance Transactions)
// über die Stripe-API – nur lesend. Empfohlen ist ein eingeschränkter Schlüssel
// (rk_…) mit Leserechten; der Schlüssel kommt ausschließlich aus der Umgebung.
package stripe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.stripe.com"

type Client struct {
	key     string
	BaseURL string
	HTTP    *http.Client
}

// New prüft den Schlüssel. Öffentliche Schlüssel (pk_) taugen nicht.
func New(key string) (*Client, error) {
	key = strings.TrimSpace(key)
	switch {
	case key == "":
		return nil, errors.New("Stripe-Schlüssel fehlt")
	case strings.HasPrefix(key, "pk_"):
		return nil, errors.New("das ist ein öffentlicher Stripe-Schlüssel (pk_…); nötig ist ein eingeschränkter Schlüssel (rk_…) mit Leserechten")
	case !strings.HasPrefix(key, "rk_") && !strings.HasPrefix(key, "sk_"):
		return nil, errors.New("unbekanntes Format des Stripe-Schlüssels")
	}
	return &Client{key: key, BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: 30 * time.Second}}, nil
}

// NewFromFile liest den Schlüssel aus einer Datei (z. B. Docker-Secret).
func NewFromFile(path string) (*Client, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("Stripe-Schlüsseldatei: %w", err)
	}
	return New(string(b))
}

// Restricted meldet, ob ein eingeschränkter Schlüssel verwendet wird (empfohlen).
func (c *Client) Restricted() bool { return strings.HasPrefix(c.key, "rk_") }

// Live meldet, ob der Schlüssel zum Live-Modus gehört (sonst Testmodus).
func (c *Client) Live() bool { return strings.Contains(c.key, "_live_") }

type Address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	PostalCode string `json:"postal_code"`
	City       string `json:"city"`
	Country    string `json:"country"`
}

type Charge struct {
	ID             string            `json:"id"`
	Amount         int64             `json:"amount"`
	Currency       string            `json:"currency"`
	Created        int64             `json:"created"`
	Description    string            `json:"description"`
	PaymentIntent  string            `json:"payment_intent"`
	Invoice        string            `json:"invoice"`
	Customer       string            `json:"customer"`
	ReceiptEmail   string            `json:"receipt_email"`
	Metadata       map[string]string `json:"metadata"`
	BillingDetails struct {
		Name    string  `json:"name"`
		Email   string  `json:"email"`
		Address Address `json:"address"`
	} `json:"billing_details"`
}

type Refund struct {
	ID       string `json:"id"`
	Amount   int64  `json:"amount"`
	Charge   string `json:"charge"`
	Currency string `json:"currency"`
}

type Payout struct {
	ID          string `json:"id"`
	Amount      int64  `json:"amount"`
	ArrivalDate int64  `json:"arrival_date"`
	Status      string `json:"status"`
}

// BalanceTx ist eine Bewegung im Stripe-Guthaben. Amount ist brutto (Zahlungen
// positiv, Erstattungen und Auszahlungen negativ), Fee die Stripe-Gebühr.
type BalanceTx struct {
	ID          string          `json:"id"`
	Type        string          `json:"type"`
	Amount      int64           `json:"amount"`
	Fee         int64           `json:"fee"`
	Net         int64           `json:"net"`
	Currency    string          `json:"currency"`
	Created     int64           `json:"created"`
	Description string          `json:"description"`
	Source      json.RawMessage `json:"source"`
}

// SourceID liefert die ID des auslösenden Objekts (Zahlung, Erstattung, Auszahlung).
func (b *BalanceTx) SourceID() string {
	var id string
	if json.Unmarshal(b.Source, &id) == nil {
		return id
	}
	var o struct {
		ID string `json:"id"`
	}
	json.Unmarshal(b.Source, &o)
	return o.ID
}

func (b *BalanceTx) object() string {
	var o struct {
		Object string `json:"object"`
	}
	json.Unmarshal(b.Source, &o)
	return o.Object
}

func (b *BalanceTx) Charge() (*Charge, bool) {
	if b.object() != "charge" {
		return nil, false
	}
	var c Charge
	return &c, json.Unmarshal(b.Source, &c) == nil
}

func (b *BalanceTx) Refund() (*Refund, bool) {
	if b.object() != "refund" {
		return nil, false
	}
	var r Refund
	return &r, json.Unmarshal(b.Source, &r) == nil
}

func (b *BalanceTx) Payout() (*Payout, bool) {
	if b.object() != "payout" {
		return nil, false
	}
	var p Payout
	return &p, json.Unmarshal(b.Source, &p) == nil
}

// APIError ist eine Fehlermeldung von Stripe (ohne Schlüssel).
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("Stripe %d: %s", e.Status, e.Message) }

// BalanceTransactions liefert alle Bewegungen ab since (älteste zuerst).
func (c *Client) BalanceTransactions(ctx context.Context, since time.Time) ([]BalanceTx, error) {
	var out []BalanceTx
	after := ""
	for page := 0; page < 1000; page++ {
		q := url.Values{}
		q.Set("limit", "100")
		q.Set("created[gte]", strconv.FormatInt(since.Unix(), 10))
		q.Add("expand[]", "data.source")
		if after != "" {
			q.Set("starting_after", after)
		}
		var res struct {
			Data    []BalanceTx `json:"data"`
			HasMore bool        `json:"has_more"`
		}
		if err := c.get(ctx, "/v1/balance_transactions?"+q.Encode(), &res); err != nil {
			return nil, err
		}
		out = append(out, res.Data...)
		if !res.HasMore || len(res.Data) == 0 {
			// Stripe liefert neueste zuerst
			for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
				out[i], out[j] = out[j], out[i]
			}
			return out, nil
		}
		after = res.Data[len(res.Data)-1].ID
	}
	return nil, errors.New("Stripe: zu viele Seiten")
}

// apiVersion ist fest, damit eine Umstellung im Stripe-Konto die Antworten nicht verändert.
// Ab 2025-03-31 liefert Stripe charge.invoice nicht mehr; daran erkennt Billbird, dass Stripe
// schon eine Rechnung ausgestellt hat (sonst entstünde eine zweite, § 14c UStG).
const apiVersion = "2025-02-24.acacia"

func (c *Client) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Stripe-Version", apiVersion)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Stripe nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != 200 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(body, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &APIError{Status: resp.StatusCode, Message: msg}
	}
	return json.Unmarshal(body, v)
}
