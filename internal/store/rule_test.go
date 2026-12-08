package store

import (
	"strings"
	"testing"
)

// Leistungszeitraum einer Regel: Buchungstag bzw. ganzer Kalendermonat, auch über
// Monats- und Jahresgrenzen und im Schaltjahr.
func TestRuleServiceRange(t *testing.T) {
	day := &Rule{}
	month := &Rule{ServicePeriod: "month"}
	cases := []struct {
		r               *Rule
		booking, fr, to string
	}{
		{day, "2026-12-01", "2026-12-01", ""},
		{month, "2026-12-01", "2026-12-01", "2026-12-31"},
		{month, "2026-12-31", "2026-12-01", "2026-12-31"},
		{month, "2027-01-04", "2027-01-01", "2027-01-31"},
		{month, "2027-02-01", "2027-02-01", "2027-02-28"},
		{month, "2028-02-15", "2028-02-01", "2028-02-29"},
		{month, "2026-04-30", "2026-04-01", "2026-04-30"},
		{month, "kaputt", "kaputt", ""},
	}
	for _, c := range cases {
		if fr, to := c.r.ServiceRange(c.booking); fr != c.fr || to != c.to {
			t.Errorf("%q %s: %s–%s, erwartet %s–%s", c.r.ServicePeriod, c.booking, fr, to, c.fr, c.to)
		}
	}
}

func TestSaveRuleOptions(t *testing.T) {
	st := openTest(t)
	c := &Customer{Name: "Abo Kunde"}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	base := func() *Rule {
		return &Rule{Name: "Abo", Active: true, MatchIBAN: "DE44500105175407324931", CustomerID: c.ID, Description: "Abo {monat}", RateBP: 1900}
	}
	r := base()
	r.AutoSend = true
	if err := st.SaveRule(r); err == nil || !strings.Contains(err.Error(), "Festschreiben") {
		t.Errorf("Versand ohne Festschreiben: %v", err)
	}
	r = base()
	r.ServicePeriod = "year"
	if err := st.SaveRule(r); err == nil {
		t.Error("unbekannter Zeitraum angenommen")
	}
	if rules, _ := st.Rules(); len(rules) != 0 {
		t.Fatalf("ungültige Regel gespeichert: %d", len(rules))
	}

	r = base()
	r.AutoFinalize, r.AutoSend, r.ServicePeriod = true, true, "month"
	if err := st.SaveRule(r); err != nil {
		t.Fatal(err)
	}
	got, err := st.Rule(r.ID)
	if err != nil || !got.AutoFinalize || !got.AutoSend || got.ServicePeriod != "month" {
		t.Fatalf("neu: %v %+v", err, got)
	}
	got.AutoSend, got.ServicePeriod = false, ""
	if err := st.SaveRule(got); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.Rule(r.ID); got.AutoSend || got.ServicePeriod != "" || !got.AutoFinalize {
		t.Fatalf("geändert: %+v", got)
	}
}
