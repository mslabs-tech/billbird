package store

import (
	"time"
)

// MissingPayment ist eine Regel mit erwartetem Rhythmus, deren nächste Zahlung ausgeblieben ist.
type MissingPayment struct {
	RuleID       int64
	RuleName     string
	CustomerName string
	LastDate     string // letzte passende Zahlung
	Expected     string // erwartet am
	OverdueFrom  string // als ausgeblieben gemeldet ab (Expected + Toleranz)
}

// addMonths rechnet Monate weiter und bleibt am Monatsende hängen (31.01. + 1 Monat = 28./29.02.),
// statt wie time.AddDate in den Folgemonat zu laufen.
func addMonths(d time.Time, months int) time.Time {
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, months, 0)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d.Day(), last)-1)
}

// expectLookbackDays: so weit zurück wird nach der letzten Zahlung gesucht (länger als der größte Rhythmus).
const expectLookbackDays = 450

// MissingRulePayments liefert aktive Regeln mit erwartetem Rhythmus, bei denen am Tag today
// (JJJJ-MM-TT) die nächste Zahlung länger als die Toleranz überfällig ist. Als Zahlung zählt jeder
// Zahlungseingang, der die Bedingungen der Regel (Auftraggeber, IBAN, Zweck) erfüllt – unabhängig
// vom Betrag und davon, ob er von der Regel oder von Hand verbucht wurde. Vor der ersten Zahlung
// gibt es keine Erwartung.
func (s *Store) MissingRulePayments(today string) ([]MissingPayment, error) {
	now, err := time.Parse("2006-01-02", today)
	if err != nil {
		return nil, err
	}
	rules, err := s.Rules()
	if err != nil {
		return nil, err
	}
	var want []Rule
	for _, r := range rules {
		if r.Active && r.ExpectMonths > 0 {
			want = append(want, r)
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	txs, err := s.FindTransactions(TxFilter{Direction: "in", From: now.AddDate(0, 0, -expectLookbackDays).Format("2006-01-02"), Limit: -1})
	if err != nil {
		return nil, err
	}
	var out []MissingPayment
	for _, r := range want {
		cond := r
		cond.MinCents, cond.MaxCents = 0, 0 // Betrag egal: auch eine abweichende Zahlung ist eine Zahlung
		last := ""
		for i := range txs { // neueste zuerst
			if cond.Matches(&txs[i]) {
				last = txs[i].BookingDate
				break
			}
		}
		if last == "" {
			continue
		}
		l, err := time.Parse("2006-01-02", last)
		if err != nil {
			continue
		}
		exp := addMonths(l, r.ExpectMonths)
		from := exp.AddDate(0, 0, r.GraceDays+1)
		if now.Before(from) {
			continue
		}
		out = append(out, MissingPayment{RuleID: r.ID, RuleName: r.Name, CustomerName: r.CustomerName, LastDate: last,
			Expected: exp.Format("2006-01-02"), OverdueFrom: from.Format("2006-01-02")})
	}
	return out, nil
}
