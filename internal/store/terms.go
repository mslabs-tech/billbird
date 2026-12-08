package store

import "database/sql"

// Zahlungsbedingungen: Zahlungsziel und Skonto kommen aus den Einstellungen, ein Kunde kann eigene haben.
// Sie werden beim Anlegen einer Rechnung (Skonto) bzw. beim Festschreiben (Fälligkeit, wenn kein Datum
// eingetragen ist) angewendet; festgeschriebene Rechnungen behalten ihre Bedingungen.

// Terms sind die für einen Kunden geltenden Zahlungsbedingungen.
type Terms struct {
	PaymentDays int
	SkontoBP    int64
	SkontoDays  int
}

// TermsFor liefert die Bedingungen für den Kunden c (nil = Vorgabe aus den Einstellungen).
func TermsFor(c *Customer, s Settings) Terms {
	t := Terms{PaymentDays: s.PaymentDays, SkontoBP: s.SkontoBP, SkontoDays: s.SkontoDays}
	if c == nil {
		return t
	}
	if c.OwnPaymentDays {
		t.PaymentDays = c.PaymentDays
	}
	switch c.SkontoMode {
	case "none":
		t.SkontoBP, t.SkontoDays = 0, 0
	case "own":
		t.SkontoBP, t.SkontoDays = c.SkontoBP, c.SkontoDays
	}
	return t
}

// ApplyTerms übernimmt das Skonto der Bedingungen in einen Rechnungsentwurf.
func (i *Invoice) ApplyTerms(t Terms) { i.SkontoBP, i.SkontoDays = t.SkontoBP, t.SkontoDays }

func (c *Customer) termsSQL() (pd, sbp, sd sql.NullInt64) {
	if c.OwnPaymentDays {
		pd = sql.NullInt64{Int64: int64(c.PaymentDays), Valid: true}
	}
	switch c.SkontoMode {
	case "none":
		sbp = sql.NullInt64{Valid: true}
	case "own":
		sbp = sql.NullInt64{Int64: c.SkontoBP, Valid: true}
		sd = sql.NullInt64{Int64: int64(c.SkontoDays), Valid: true}
	}
	return
}

// checkTerms prüft die Bedingungen eines Kunden; das Skonto muss in das (wirksame) Zahlungsziel passen.
func (s *Store) checkTerms(c *Customer) error {
	switch c.SkontoMode {
	case "", "none":
	case "own":
		if c.SkontoBP <= 0 || c.SkontoBP > 9999 || c.SkontoDays <= 0 || c.SkontoDays > 365 {
			return invalidf("Eigenes Skonto: Prozentsatz über 0 und unter 100 %%, Frist 1 bis 365 Tage.")
		}
	default:
		return invalidf("Skonto-Einstellung unbekannt.")
	}
	if c.OwnPaymentDays && (c.PaymentDays < 0 || c.PaymentDays > 365) {
		return invalidf("Zahlungsziel 0 bis 365 Tage.")
	}
	set, err := s.Settings()
	if err != nil {
		return err
	}
	if t := TermsFor(c, set); t.SkontoDays > 0 && t.SkontoDays > t.PaymentDays {
		return invalidf("Die Skontofrist (%d Tage) ist länger als das Zahlungsziel (%d Tage).", t.SkontoDays, t.PaymentDays)
	}
	return nil
}
