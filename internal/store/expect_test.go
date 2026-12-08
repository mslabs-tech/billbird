package store

import (
	"testing"
	"time"

	"billbird/internal/bank"
)

func TestAddMonths(t *testing.T) {
	cases := []struct {
		from   string
		months int
		want   string
	}{
		{"2026-11-01", 1, "2026-12-01"},
		{"2026-12-15", 1, "2027-01-15"}, // Jahreswechsel
		{"2026-01-31", 1, "2026-02-28"}, // Monatsende
		{"2028-01-31", 1, "2028-02-29"}, // Schaltjahr
		{"2026-03-31", 1, "2026-04-30"},
		{"2026-08-31", 6, "2027-02-28"},
		{"2028-02-29", 12, "2029-02-28"},
	}
	for _, c := range cases {
		d, _ := time.Parse("2006-01-02", c.from)
		if got := addMonths(d, c.months).Format("2006-01-02"); got != c.want {
			t.Errorf("%s + %d: %s, erwartet %s", c.from, c.months, got, c.want)
		}
	}
}

// Ausbleibende Zahlung: erst nach Ablauf der Toleranz gemeldet; jede Zahlung, die die Bedingungen
// erfüllt, zählt (auch mit anderem Betrag); nichts ohne erste Zahlung, bei inaktiver Regel oder ohne Rhythmus.
func TestMissingRulePayments(t *testing.T) {
	st := openTest(t)
	c := &Customer{Name: "Abo Kunde"}
	st.CreateCustomer(c)
	const iban = "DE44500105175407324931"
	abo := &Rule{Name: "Abo", Active: true, MatchIBAN: iban, MinCents: 2000, MaxCents: 2000, CustomerID: c.ID,
		Description: "Abo", ExpectMonths: 1, GraceDays: 7}
	none := &Rule{Name: "Ohne Rhythmus", Active: true, MatchCounterparty: "einmal", CustomerID: c.ID, Description: "x"}
	never := &Rule{Name: "Nie gezahlt", Active: true, MatchCounterparty: "niemand", CustomerID: c.ID, Description: "x", ExpectMonths: 1}
	for _, r := range []*Rule{abo, none, never} {
		if err := st.SaveRule(r); err != nil {
			t.Fatal(err)
		}
	}
	bad := &Rule{Name: "x", Active: true, MatchPurpose: "x", CustomerID: c.ID, Description: "x", ExpectMonths: 5}
	if err := st.SaveRule(bad); err == nil {
		t.Error("Rhythmus 5 angenommen")
	}
	bad.ExpectMonths, bad.GraceDays = 1, 61
	if err := st.SaveRule(bad); err == nil {
		t.Error("Toleranz 61 angenommen")
	}
	imp := []bank.Transaction{
		csvTx("2026-10-01", 2000, "Abo Kunde", iban, "Abo"),
		csvTx("2026-11-01", 2000, "Abo Kunde", iban, "Abo"),
		csvTx("2026-11-20", 2000, "Einmal GmbH", "DE89370400440532013000", "einmal"),
		csvTx("2026-12-03", 2000, "Andere", "DE02120300000000202051", "Abo"), // andere IBAN zählt nicht
	}
	bank.AssignKeys(imp, "")
	if _, _, err := st.ImportTransactions(imp); err != nil {
		t.Fatal(err)
	}
	check := func(today string, want int) []MissingPayment {
		t.Helper()
		got, err := st.MissingRulePayments(today)
		if err != nil || len(got) != want {
			t.Fatalf("%s: %v %+v", today, err, got)
		}
		return got
	}
	check("2026-12-01", 0)
	check("2026-12-08", 0) // erwartet 01.12., Toleranz 7 Tage: bis einschließlich 08.12. kein Hinweis
	m := check("2026-12-09", 1)[0]
	if m.RuleID != abo.ID || m.LastDate != "2026-11-01" || m.Expected != "2026-12-01" || m.OverdueFrom != "2026-12-09" || m.CustomerName != "Abo Kunde" {
		t.Errorf("Eintrag: %+v", m)
	}
	// Zahlung mit anderem Betrag (außerhalb der Regelgrenzen) zählt als Zahlung
	more := []bank.Transaction{csvTx("2026-12-10", 4000, "Abo Kunde", iban, "Abo Dez+Jan")}
	bank.AssignKeys(more, "x")
	st.ImportTransactions(more)
	check("2026-12-20", 0)
	check("2027-01-18", 1) // 10.12. + 1 Monat = 10.01., + 7 Tage → ab 18.01.
	// Regel inaktiv: kein Hinweis
	abo.Active = false
	st.SaveRule(abo)
	check("2027-01-18", 0)
}
