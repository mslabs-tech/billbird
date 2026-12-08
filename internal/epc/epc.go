// Package epc erzeugt den „GiroCode“ (EPC-QR-Code, EPC069-12 Version 002) für SEPA-Überweisungen:
// Banking-Apps lesen daraus Empfänger, IBAN, Betrag und Verwendungszweck.
package epc

import (
	"errors"
	"strings"

	"billbird/internal/money"
	"rsc.io/qr"
)

// Höchstlängen nach EPC069-12 (in Zeichen, UTF-8).
const (
	maxName      = 70
	maxReference = 140
	maxCents     = 99999999999 // 999.999.999,99 €
)

// Transfer ist eine Überweisung in Euro. BIC ist im SEPA-Raum optional.
type Transfer struct {
	Name      string
	IBAN      string
	BIC       string
	Cents     int64
	Reference string // unstrukturierter Verwendungszweck
}

// Payload liefert den Inhalt des QR-Codes. Name und Verwendungszweck werden auf die erlaubte Länge gekürzt
// (zeichenweise, nie mitten in einem Umlaut); Zeilenumbrüche darin werden zu Leerzeichen.
func Payload(t Transfer) (string, error) {
	iban := strings.ToUpper(strings.ReplaceAll(t.IBAN, " ", ""))
	name := clip(t.Name, maxName)
	switch {
	case iban == "":
		return "", errors.New("IBAN fehlt")
	case name == "":
		return "", errors.New("Empfänger fehlt")
	case t.Cents < 1 || t.Cents > maxCents:
		return "", errors.New("Betrag muss zwischen 0,01 € und 999.999.999,99 € liegen")
	}
	return strings.Join([]string{
		"BCD", "002", "1", "SCT", strings.ToUpper(strings.ReplaceAll(t.BIC, " ", "")), name, iban,
		"EUR" + money.Plain(t.Cents, 2), "", "", clip(t.Reference, maxReference),
	}, "\n"), nil
}

// PNG liefert den QR-Code als PNG (Fehlerkorrektur M, wie von EPC069-12 empfohlen).
func PNG(t Transfer) ([]byte, error) {
	p, err := Payload(t)
	if err != nil {
		return nil, err
	}
	code, err := qr.Encode(p, qr.M)
	if err != nil {
		return nil, err
	}
	return code.PNG(), nil
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimSpace(string(r))
}
