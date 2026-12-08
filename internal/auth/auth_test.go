package auth

import (
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	h, err := HashPassword("korrekt-pferd-batterie")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword("korrekt-pferd-batterie", h) || VerifyPassword("falsch-falsch-falsch", h) {
		t.Fatal("Passwortprüfung fehlerhaft")
	}
	if _, err := HashPassword("kurz"); err == nil {
		t.Fatal("zu kurzes Passwort akzeptiert")
	}
}

func TestTOTPRFC6238(t *testing.T) {
	// RFC 6238 Anhang B, SHA1, Geheimnis "12345678901234567890"
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	code, _ := totp(secret, 59/30)
	if code != "287082" {
		t.Fatal(code)
	}
	step, ok := VerifyTOTP(secret, "287082", time.Unix(59, 0), 0)
	if !ok {
		t.Fatal("gültiger Code abgelehnt")
	}
	if _, ok := VerifyTOTP(secret, "287082", time.Unix(59, 0), step); ok {
		t.Fatal("Code darf nicht zweimal gelten")
	}
}
