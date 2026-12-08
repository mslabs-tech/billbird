package stripe

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// WebhookTolerance: so alt darf eine signierte Benachrichtigung höchstens sein
// (Schutz gegen Wiederholung abgefangener Nachrichten).
const WebhookTolerance = 5 * time.Minute

// Event ist der geprüfte Kopf einer Webhook-Benachrichtigung. Den Inhalt nutzt
// Billbird bewusst nicht: die Daten werden danach selbst über die API abgerufen.
type Event struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Livemode bool   `json:"livemode"`
}

var ErrSignature = errors.New("Stripe-Signatur ungültig")

// LoadWebhookSecret liest das Signaturgeheimnis (whsec_…) aus einer Datei oder direkt.
func LoadWebhookSecret(value, file string) (string, error) {
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		value = string(b)
	}
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "whsec_") {
		return "", errors.New("Webhook-Signaturgeheimnis muss mit whsec_ beginnen")
	}
	return value, nil
}

// VerifyWebhook prüft den Header Stripe-Signature (t=…,v1=…): HMAC-SHA256 über
// „t.Inhalt“ mit dem Signaturgeheimnis, höchstens WebhookTolerance alt.
func VerifyWebhook(payload []byte, header, secret string, now time.Time) (Event, error) {
	var ev Event
	if secret == "" || header == "" {
		return ev, ErrSignature
	}
	var ts int64 = -1
	var sigs [][]byte
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				ts = n
			}
		case "v1":
			if b, err := hex.DecodeString(v); err == nil {
				sigs = append(sigs, b)
			}
		}
	}
	if ts < 0 || len(sigs) == 0 {
		return ev, ErrSignature
	}
	if d := now.Sub(time.Unix(ts, 0)); d > WebhookTolerance || d < -WebhookTolerance {
		return ev, ErrSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(ts, 10)))
	mac.Write([]byte("."))
	mac.Write(payload)
	want := mac.Sum(nil)
	ok := false
	for _, s := range sigs {
		if hmac.Equal(s, want) {
			ok = true
		}
	}
	if !ok {
		return ev, ErrSignature
	}
	if err := json.Unmarshal(payload, &ev); err != nil || ev.ID == "" {
		return ev, errors.New("Stripe-Benachrichtigung unlesbar")
	}
	return ev, nil
}

// SignWebhook erzeugt einen gültigen Header (für Tests und zum Ausprobieren).
func SignWebhook(payload []byte, secret string, t time.Time) string {
	mac := hmac.New(sha256.New, []byte(secret))
	ts := strconv.FormatInt(t.Unix(), 10)
	mac.Write([]byte(ts + "."))
	mac.Write(payload)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}
