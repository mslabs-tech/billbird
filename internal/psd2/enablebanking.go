// Package psd2 ruft Kontoumsätze über die PSD2-Schnittstelle von Enable Banking
// ab (https://enablebanking.com, kostenloser Modus für eigene Konten).
package psd2

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"billbird/internal/bank"
	"billbird/internal/money"
)

const DefaultBaseURL = "https://api.enablebanking.com"

type Client struct {
	AppID   string
	Key     *rsa.PrivateKey
	BaseURL string
	HTTP    *http.Client
}

// New lädt den privaten Schlüssel der Enable-Banking-Anwendung (PEM, PKCS#1 oder PKCS#8).
func New(appID, keyFile string) (*Client, error) {
	data, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("Schlüssel lesen: %w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("Schlüsseldatei ist kein PEM")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rk, ok := k.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("Schlüssel ist kein RSA-Schlüssel")
		}
		key = rk
	} else {
		return nil, errors.New("privater Schlüssel nicht lesbar")
	}
	return &Client{AppID: appID, Key: key, BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: 60 * time.Second}}, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// token erzeugt das signierte JWT (RS256), maximal 24 h gültig laut API.
func (c *Client) token() (string, error) {
	now := time.Now().Unix()
	h, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "RS256", "kid": c.AppID})
	p, _ := json.Marshal(map[string]any{"iss": "enablebanking.com", "aud": "api.enablebanking.com", "iat": now, "exp": now + 3600})
	signing := b64(h) + "." + b64(p)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.Key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + b64(sig), nil
}

// APIError ist eine Fehlerantwort der API.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Enable Banking %d %s: %s", e.Status, e.Code, e.Message)
}

// SessionInvalid: die Bankfreigabe ist abgelaufen oder widerrufen.
func (e *APIError) SessionInvalid() bool {
	return e.Status == 401 || e.Status == 403 || strings.Contains(e.Code, "EXPIRED") || strings.Contains(e.Code, "SESSION")
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	tok, err := c.token()
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Code    any    `json:"code"`
			Error   string `json:"error"`
			Message string `json:"message"`
			Detail  any    `json:"detail"`
		}
		json.Unmarshal(data, &e)
		msg := e.Message
		if msg == "" {
			msg = strings.TrimSpace(string(data))
			if len(msg) > 300 {
				msg = msg[:300]
			}
		}
		code := e.Error
		if code == "" && e.Code != nil {
			code = fmt.Sprint(e.Code)
		}
		return &APIError{Status: resp.StatusCode, Code: code, Message: msg}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

type ASPSP struct {
	Name                   string   `json:"name"`
	Country                string   `json:"country"`
	Logo                   string   `json:"logo"`
	PSUTypes               []string `json:"psu_types"`
	MaximumConsentValidity int64    `json:"maximum_consent_validity"`
	Beta                   bool     `json:"beta"`
}

// ASPSPs listet die Banken eines Landes, die Kontoinformationen (AIS) anbieten.
func (c *Client) ASPSPs(ctx context.Context, country string) ([]ASPSP, error) {
	var out struct {
		ASPSPs []ASPSP `json:"aspsps"`
	}
	q := url.Values{"country": {country}, "service": {"AIS"}}
	err := c.do(ctx, "GET", "/aspsps?"+q.Encode(), nil, &out)
	return out.ASPSPs, err
}

// StartAuth beginnt die Freigabe; der Nutzer wird zur zurückgegebenen URL geleitet.
func (c *Client) StartAuth(ctx context.Context, a ASPSP, psuType, redirectURL, state string) (string, error) {
	validity := time.Duration(a.MaximumConsentValidity) * time.Second
	if validity <= 0 || validity > 180*24*time.Hour {
		validity = 180 * 24 * time.Hour
	}
	until := time.Now().UTC().Add(validity - time.Hour).Format("2006-01-02T15:04:05.000000-07:00")
	body := map[string]any{
		"access":       map[string]any{"valid_until": until},
		"aspsp":        map[string]string{"name": a.Name, "country": a.Country},
		"state":        state,
		"redirect_url": redirectURL,
		"psu_type":     psuType,
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := c.do(ctx, "POST", "/auth", body, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", errors.New("Enable Banking lieferte keine Weiterleitungsadresse")
	}
	return out.URL, nil
}

type Account struct {
	UID       string `json:"uid"`
	AccountID struct {
		IBAN string `json:"iban"`
	} `json:"account_id"`
	Name     string `json:"name"`
	Product  string `json:"product"`
	Currency string `json:"currency"`
}

type Session struct {
	SessionID string    `json:"session_id"`
	Accounts  []Account `json:"accounts"`
	Access    struct {
		ValidUntil string `json:"valid_until"`
	} `json:"access"`
}

// CreateSession tauscht den Code aus der Weiterleitung gegen eine Sitzung.
func (c *Client) CreateSession(ctx context.Context, code string) (*Session, error) {
	var s Session
	if err := c.do(ctx, "POST", "/sessions", map[string]string{"code": code}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (c *Client) DeleteSession(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/sessions/"+url.PathEscape(id), nil, nil)
}

type amount struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}

type party struct {
	Name string `json:"name"`
}

type acct struct {
	IBAN  string `json:"iban"`
	Other *struct {
		Identification string `json:"identification"`
	} `json:"other"`
}

type transaction struct {
	EntryReference       string   `json:"entry_reference"`
	TransactionID        string   `json:"transaction_id"`
	TransactionAmount    amount   `json:"transaction_amount"`
	Creditor             *party   `json:"creditor"`
	CreditorAccount      *acct    `json:"creditor_account"`
	Debtor               *party   `json:"debtor"`
	DebtorAccount        *acct    `json:"debtor_account"`
	CreditDebitIndicator string   `json:"credit_debit_indicator"`
	Status               string   `json:"status"`
	BookingDate          string   `json:"booking_date"`
	ValueDate            string   `json:"value_date"`
	TransactionDate      string   `json:"transaction_date"`
	RemittanceInfo       []string `json:"remittance_information"`
	Note                 string   `json:"note"`
	BankTransactionCode  *struct {
		Description string `json:"description"`
	} `json:"bank_transaction_code"`
}

// Convert bildet eine API-Buchung auf das interne Format ab.
func (t *transaction) Convert() (bank.Transaction, bool) {
	cents, err := money.ParseDecimal(t.TransactionAmount.Amount, 2)
	if err != nil {
		return bank.Transaction{}, false
	}
	if cents < 0 {
		cents = -cents
	}
	out := bank.Transaction{
		BookingDate: t.BookingDate,
		ValueDate:   t.ValueDate,
		Currency:    strings.ToUpper(t.TransactionAmount.Currency),
		Purpose:     strings.Join(strings.Fields(strings.Join(t.RemittanceInfo, " ")), " "),
	}
	if out.BookingDate == "" {
		out.BookingDate = firstNonEmpty(t.ValueDate, t.TransactionDate)
	}
	if out.BookingDate == "" {
		return out, false
	}
	name := func(p *party) string {
		if p == nil {
			return ""
		}
		return p.Name
	}
	iban := func(a *acct) string {
		if a == nil {
			return ""
		}
		if a.IBAN != "" {
			return a.IBAN
		}
		if a.Other != nil {
			return a.Other.Identification
		}
		return ""
	}
	if t.CreditDebitIndicator == "DBIT" {
		out.AmountCents = -cents
		out.Counterparty, out.IBAN = name(t.Creditor), iban(t.CreditorAccount)
	} else {
		out.AmountCents = cents
		out.Counterparty, out.IBAN = name(t.Debtor), iban(t.DebtorAccount)
	}
	out.IBAN = strings.ToUpper(strings.ReplaceAll(out.IBAN, " ", ""))
	if out.Purpose == "" {
		if t.Note != "" {
			out.Purpose = t.Note
		} else if t.BankTransactionCode != nil {
			out.Purpose = t.BankTransactionCode.Description
		}
	}
	if out.Currency == "" {
		out.Currency = "EUR"
	}
	if t.EntryReference != "" {
		out.Key = "eb:" + t.EntryReference
	}
	return out, true
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// Transactions holt alle gebuchten Umsätze ab dateFrom (alle Seiten).
func (c *Client) Transactions(ctx context.Context, accountUID string, dateFrom time.Time) ([]bank.Transaction, error) {
	var out []bank.Transaction
	cont := ""
	for page := 0; page < 200; page++ {
		q := url.Values{"date_from": {dateFrom.Format("2006-01-02")}, "transaction_status": {"BOOK"}}
		if cont != "" {
			q.Set("continuation_key", cont)
		}
		var resp struct {
			Transactions    []transaction `json:"transactions"`
			ContinuationKey *string       `json:"continuation_key"`
		}
		if err := c.do(ctx, "GET", "/accounts/"+url.PathEscape(accountUID)+"/transactions?"+q.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		for i := range resp.Transactions {
			t := &resp.Transactions[i]
			if t.Status != "" && t.Status != "BOOK" {
				continue
			}
			if bt, ok := t.Convert(); ok {
				out = append(out, bt)
			}
		}
		if resp.ContinuationKey == nil || *resp.ContinuationKey == "" {
			break
		}
		cont = *resp.ContinuationKey
	}
	bank.AssignKeys(out, "ebh:") // nur Buchungen ohne Bank-Referenz
	return out, nil
}
