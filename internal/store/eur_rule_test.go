package store

import (
	"errors"
	"testing"
)

func TestTenDayWindow(t *testing.T) {
	for _, c := range []struct {
		paid, other string
		ok          bool
	}{
		{"2026-12-21", "", false}, {"2026-12-22", "2027", true}, {"2026-12-31", "2027", true},
		{"2027-01-01", "2026", true}, {"2027-01-10", "2026", true}, {"2027-01-11", "", false},
		{"2028-02-29", "", false}, {"", "", false}, {"kaputt", "", false},
	} {
		if o, ok := TenDayWindow(c.paid); o != c.other || ok != c.ok {
			t.Errorf("%s: %q %v", c.paid, o, ok)
		}
	}
	var ve ValidationError
	for _, c := range []struct {
		paid, year string
		ok         bool
	}{
		{"2027-01-05", "", true}, {"2027-01-05", "2027", true}, {"2027-01-05", "2026", true},
		{"2027-01-05", "2025", false}, {"2027-01-05", "2028", false}, {"2027-01-11", "2026", false},
		{"2026-12-22", "2027", true}, {"2026-12-21", "2027", false}, {"", "2026", false}, {"x", "2026", false},
	} {
		err := CheckEURYear(c.paid, c.year)
		if (err == nil) != c.ok || (err != nil && !errors.As(err, &ve)) {
			t.Errorf("%s → %s: %v", c.paid, c.year, err)
		}
	}
}

// USt-Vorauszahlung für Dezember 2026, gezahlt am 08.01.2027: per 10-Tage-Regel
// zählt sie in 2026. Werte von Hand: 2026 Ausgaben 500 + 300 = 800 €, 2027 = 0.
func TestEURTenDayRule(t *testing.T) {
	st := invoiceStore(t, false)
	receipt(t, st, "expense", "2026-11-10", "2026-11-10", "ust_zahlung", 50000, 0)
	dec := receipt(t, st, "expense", "2027-01-08", "2027-01-08", "ust_zahlung", 30000, 0)
	receipt(t, st, "expense", "2027-01-20", "2027-01-20", "ust_zahlung", 20000, 0)         // außerhalb des Fensters
	once := receipt(t, st, "expense", "2026-12-28", "2026-12-28", "software", 11900, 1900) // einmalig: kein Hinweis

	ust := func(year string) int64 {
		e, err := st.EUR(year, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range e.Expenses {
			if l.Key == "ust_zahlung" {
				return l.Cents
			}
		}
		return 0
	}
	if ust("2026") != 50000 || ust("2027") != 50000 {
		t.Fatalf("vorher: %d / %d", ust("2026"), ust("2027"))
	}
	e, _ := st.EUR("2026", false)
	if len(e.TenDay) != 1 || e.TenDay[0].ID != dec.ID || e.TenDay[0].Year != "2027" || e.TenDay[0].Other != "2026" || e.TenDay[0].Assigned {
		t.Fatalf("Hinweis 2026: %+v", e.TenDay)
	}
	_ = once

	dec.EURYear = "2026"
	if err := st.SaveReceipt(dec); err != nil {
		t.Fatal(err)
	}
	if ust("2026") != 80000 || ust("2027") != 20000 {
		t.Fatalf("nachher: %d / %d", ust("2026"), ust("2027"))
	}
	e, _ = st.EUR("2027", false)
	if len(e.TenDay) != 1 || !e.TenDay[0].Assigned || e.TenDay[0].Year != "2026" || e.TenDay[0].Other != "2027" {
		t.Fatalf("Hinweis 2027: %+v", e.TenDay)
	}

	// unzulässige Zuordnung
	dec.EURYear = "2025"
	if err := st.SaveReceipt(dec); err == nil {
		t.Error("2025 akzeptiert")
	}
	// Zahlungsdatum ändern setzt die Zuordnung zurück
	if err := st.SetReceiptPaid(dec.ID, "2027-01-15", "bank"); err != nil {
		t.Fatal(err)
	}
	if ust("2026") != 50000 || ust("2027") != 50000 {
		t.Errorf("nach neuem Zahlungsdatum: %d / %d", ust("2026"), ust("2027"))
	}
}

// Monatsrechnung aus einer Vorlage, bezahlt am 03.01.2027 für Dezember: zählt per Regel in 2026.
func TestEURTenDayRuleInvoice(t *testing.T) {
	st := invoiceStore(t, false)
	inv := paidInvoice(t, st, false, "2026-12-15", "2027-01-03", 100000, 1900) // 1.000 + 190
	if err := st.SetInvoiceEURYear(inv.ID, "2025"); err == nil {
		t.Error("2025 akzeptiert")
	}
	if err := st.SetInvoiceEURYear(inv.ID, "2026"); err != nil {
		t.Fatal(err)
	}
	e26, _ := st.EUR("2026", false)
	e27, _ := st.EUR("2027", false)
	if e26.IncomeTotal != 119000 || e27.IncomeTotal != 0 {
		t.Errorf("Einnahmen 2026 %d, 2027 %d", e26.IncomeTotal, e27.IncomeTotal)
	}
	// Rechnung bleibt unverändert festgeschrieben (Trigger würde sonst abbrechen)
	got, _ := st.Invoice(inv.ID)
	if got.EURYear != "2026" || got.Number != inv.Number || got.GrossCents != 119000 {
		t.Errorf("Rechnung %+v", got.EURYear)
	}
	// zurück auf Jahr der Zahlung → gespeichert als leer
	if err := st.SetInvoiceEURYear(inv.ID, "2027"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Invoice(inv.ID); got.EURYear != "" {
		t.Errorf("EURYear %q", got.EURYear)
	}
	// Entwurf und unbezahlt: nicht möglich
	open := paidInvoice(t, st, false, "2026-12-15", "", 1000, 1900)
	if err := st.SetInvoiceEURYear(open.ID, "2026"); err == nil {
		t.Error("unbezahlte Rechnung akzeptiert")
	}
}

func TestReceiptValidate(t *testing.T) {
	st := invoiceStore(t, false)
	ok := func() *Receipt {
		return &Receipt{Kind: "expense", Date: "2026-03-01", Category: "software", GrossCents: 11900, TaxCents: 1900, NetCents: 10000}
	}
	for name, mod := range map[string]func(r *Receipt){
		"ohne Kategorie":       func(r *Receipt) { r.Category = "" },
		"falsche Belegart":     func(r *Receipt) { r.Category = "erloese" },
		"ohne Datum":           func(r *Receipt) { r.Date = "" },
		"Datum ungültig":       func(r *Receipt) { r.Date = "2026-02-30" },
		"zu groß":              func(r *Receipt) { r.GrossCents, r.NetCents = MaxTotalCents+1, MaxTotalCents+1-1900 },
		"Summe stimmt nicht":   func(r *Receipt) { r.NetCents = 9999 },
		"Vorzeichen":           func(r *Receipt) { r.GrossCents, r.NetCents = -11900, -13800 },
		"Steuer > Brutto":      func(r *Receipt) { r.GrossCents, r.TaxCents, r.NetCents = 1000, 2000, -1000 },
		"Zahlungsdatum kaputt": func(r *Receipt) { r.PaidAt = "2026-13-01" },
		"Fälligkeit kaputt":    func(r *Receipt) { r.DueDate = "morgen" },
		"Vorsteuer bei USt":    func(r *Receipt) { r.Category = "ust_zahlung" },
		"EÜR-Jahr unbezahlt":   func(r *Receipt) { r.EURYear = "2025" },
	} {
		r := ok()
		mod(r)
		var ve ValidationError
		if err := st.SaveReceipt(r); !errors.As(err, &ve) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// gültig, auch als Gutschrift (alles negativ) und am 29.02. im Schaltjahr
	for _, r := range []*Receipt{ok(),
		{Kind: "expense", Date: "2028-02-29", Category: "software", GrossCents: -11900, TaxCents: -1900, NetCents: -10000, PaidAt: "2028-02-29"}} {
		if err := st.SaveReceipt(r); err != nil {
			t.Errorf("gültiger Beleg abgelehnt: %v", err)
		}
	}
	if rs, _ := st.Receipts(ReceiptFilter{Limit: -1}); len(rs) != 2 {
		t.Errorf("gespeichert: %d", len(rs))
	}
}

// Hinweise zur 10-Tage-Regel nennen nur tatsächlich geflossene Beträge: bei Teilzahlung nur die Zahlung am Tag
// der vollständigen Zahlung (nur sie wird verschoben), Ausbuchungen (nichts geflossen) gar nicht.
func TestTenDayCasesOnlyPayments(t *testing.T) {
	st := invoiceStore(t, false)
	// derselbe Kunde in drei Monaten → regelmäßig
	for _, d := range []string{"2025-09-01", "2025-10-01", "2025-11-02"} {
		paidInvoice(t, st, false, d, d, 10000, 1900)
	}
	part := paidInvoice(t, st, false, "2025-12-01", "", 100000, 1900) // 1.190,00
	pay(t, st, part.ID, "2025-12-10", 90000)
	pay(t, st, part.ID, "2026-01-04", 29000)
	bad := paidInvoice(t, st, false, "2025-12-01", "", 10000, 1900)
	if _, err := st.WriteOff(bad.ID, "2025-12-28", "Insolvenz"); err != nil {
		t.Fatal(err)
	}
	e, err := st.EUR("2025", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.TenDay) != 1 || e.TenDay[0].ID != part.ID || e.TenDay[0].Cents != 29000 || e.TenDay[0].PaidAt != "2026-01-04" {
		t.Fatalf("Hinweise: %+v", e.TenDay)
	}
	// Zuordnung zu 2025 verschiebt genau diese 290,00 (netto 243,70 + USt 46,30)
	if err := st.SetInvoiceEURYear(part.ID, "2025"); err != nil {
		t.Fatal(err)
	}
	e26, _ := st.EUR("2026", false)
	if e26.IncomeTotal != 0 {
		t.Errorf("2026: %d", e26.IncomeTotal)
	}
}
