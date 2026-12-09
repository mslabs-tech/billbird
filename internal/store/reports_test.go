package store

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// Auswertung = EÜR ohne Steuerzeilen und Anlagegüter; Bewirtung voll.
func TestBuildReport(t *testing.T) {
	st := invoiceStore(t, false)
	paidInvoice(t, st, false, "2026-02-20", "2026-03-01", 100000, 1900)
	paidInvoice(t, st, false, "2025-12-20", "2026-01-05", 50000, 700)
	paidInvoice(t, st, false, "2025-03-01", "2025-03-10", 40000, 1900) // Vorjahr
	receipt(t, st, "income", "2026-05-01", "2026-05-02", "einnahme_sonstige", 11900, 1900)
	receipt(t, st, "expense", "2026-04-01", "2026-04-01", "software", 11900, 1900)
	receipt(t, st, "expense", "2026-06-01", "2026-06-30", "bewirtung", 11900, 1900)
	receipt(t, st, "expense", "2026-07-01", "2026-07-01", "anlage", 238000, 38000)
	receipt(t, st, "expense", "2026-02-10", "2026-02-10", "ust_zahlung", 50000, 0)
	receipt(t, st, "expense", "2025-04-01", "2025-04-01", "software", 5950, 950) // Vorjahr

	r, err := st.BuildReport(day("2026-01-01"), day("2026-12-31"), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Income != 160000 || r.Expense != 20000 || r.Profit != 140000 || r.MarginPct != 88 {
		t.Fatalf("Einnahmen %d, Ausgaben %d, Gewinn %d, Marge %d", r.Income, r.Expense, r.Profit, r.MarginPct)
	}
	if r.PrevIncome != 40000 || r.PrevExpense != 5000 || r.PrevProfit != 35000 {
		t.Fatalf("Vorjahr: %d/%d/%d", r.PrevIncome, r.PrevExpense, r.PrevProfit)
	}
	if r.Weekly || len(r.Buckets) != 12 {
		t.Fatalf("%d Abschnitte, wöchentlich %v", len(r.Buckets), r.Weekly)
	}
	want := map[int][2]int64{0: {50000, 0}, 2: {100000, 0}, 3: {0, 10000}, 4: {10000, 0}, 5: {0, 10000}}
	var sumI, sumE int64
	for i, b := range r.Buckets {
		w := want[i]
		if b.Income != w[0] || b.Expense != w[1] {
			t.Errorf("%s: %d/%d, erwartet %d/%d", b.LongLabel, b.Income, b.Expense, w[0], w[1])
		}
		sumI, sumE = sumI+b.Income, sumE+b.Expense
	}
	last := r.Buckets[11]
	if sumI != r.Income || sumE != r.Expense || last.Cum != r.Profit || last.PrevCum != r.PrevProfit {
		t.Fatalf("Summen der Abschnitte passen nicht: %d %d %d %d", sumI, sumE, last.Cum, last.PrevCum)
	}
	if r.Buckets[2].PrevCum != 40000 || r.Buckets[3].PrevCum != 35000 {
		t.Fatalf("Vorjahr kumuliert: %d, %d", r.Buckets[2].PrevCum, r.Buckets[3].PrevCum)
	}
	// Anteile summieren sich zur Gesamtsumme
	var cat int64
	for _, s := range r.ExpenseByCat {
		cat += s.Cents
	}
	if cat != r.Expense || r.ExpenseByCat[0].Key != "software" && r.ExpenseByCat[0].Key != "bewirtung" {
		t.Fatalf("Kategorien: %+v", r.ExpenseByCat)
	}
	// Zahlungsdauer: 9 Tage (20.02.–01.03.) und 16 Tage (20.12.–05.01.) → Ø 12,5 → 13
	if r.InvoicesPaid != 2 || r.AvgPayDays != 13 {
		t.Fatalf("Zahlungsdauer: %d Rechnungen, Ø %d", r.InvoicesPaid, r.AvgPayDays)
	}
}

// Kurze Zeiträume wochenweise, Wochen beginnen am Montag, nichts geht verloren.
func TestBuildReportWeekly(t *testing.T) {
	st := invoiceStore(t, false)
	receipt(t, st, "expense", "2026-01-01", "2026-01-01", "software", 1190, 190) // Donnerstag, KW 1
	receipt(t, st, "expense", "2026-01-31", "2026-01-31", "software", 2380, 380) // Samstag, KW 5
	r, err := st.BuildReport(day("2026-01-01"), day("2026-01-31"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Weekly || len(r.Buckets) != 5 || r.Buckets[0].Start != "2025-12-29" || r.Buckets[0].Label != "KW 1" {
		t.Fatalf("%v %d %+v", r.Weekly, len(r.Buckets), r.Buckets[0])
	}
	if r.Buckets[0].Expense != 1000 || r.Buckets[4].Expense != 2000 || r.Expense != 3000 {
		t.Fatalf("Wochen: %+v", r.Buckets)
	}
}

func TestSmallBusinessStatus(t *testing.T) {
	st := invoiceStore(t, true)
	paidInvoice(t, st, true, "2025-05-01", "2025-05-02", 2_000_000, 0) // Vorjahr 20.000 €
	paidInvoice(t, st, true, "2026-01-10", "2026-01-15", 1_000_000, 0) // 10.000 €
	receipt(t, st, "income", "2026-02-01", "2026-02-01", "einnahme_sonstige", 100_000, 0)
	receipt(t, st, "income", "2026-02-02", "2026-02-02", "ust_erstattung", 50_000, 0) // zählt nicht zum Umsatz

	// Stichtag 31.03.2026 (90. Tag): 11.000 € → hochgerechnet 11.000 × 365 / 90 = 44.611,11 €
	c, err := st.SmallBusinessStatus(day("2026-03-31"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Revenue != 1_100_000 || c.PrevRevenue != 2_000_000 || c.Projected != 4_461_111 || c.Status != "over" && c.Status != "warn" {
		t.Fatalf("%+v", c)
	}
	if c.Status != "warn" || c.PrevOver || c.Pct != 44 || c.ProjectedPct != 178 {
		t.Fatalf("Status %s, %d %%, hochgerechnet %d %%", c.Status, c.Pct, c.ProjectedPct)
	}
	// Anfang Januar: keine Hochrechnung
	c, _ = st.SmallBusinessStatus(day("2026-01-05"))
	if c.Projected != c.Revenue || c.Status != "ok" {
		t.Fatalf("Jahresanfang: %+v", c)
	}
	// über 25.000 € im laufenden Jahr → over; über 100.000 € → hard
	paidInvoice(t, st, true, "2026-04-01", "2026-04-02", 1_500_000, 0)
	if c, _ = st.SmallBusinessStatus(day("2026-04-30")); c.Status != "over" {
		t.Fatalf("über 25.000: %s", c.Status)
	}
	paidInvoice(t, st, true, "2026-05-01", "2026-05-02", 8_000_000, 0)
	if c, _ = st.SmallBusinessStatus(day("2026-05-31")); c.Status != "hard" {
		t.Fatalf("über 100.000: %s", c.Status)
	}
	// Vorjahr über der Grenze
	if c, _ = st.SmallBusinessStatus(day("2027-02-01")); !c.PrevOver || c.Status != "over" {
		t.Fatalf("Vorjahr über Grenze: %+v", c)
	}
}

func TestExpectedIncome(t *testing.T) {
	st := invoiceStore(t, false)
	a := paidInvoice(t, st, false, "2026-03-01", "", 10000, 1900) // fällig 15.03.
	paidInvoice(t, st, false, "2026-03-20", "", 20000, 1900)      // fällig 03.04.
	paidInvoice(t, st, false, "2026-05-01", "", 30000, 1900)      // fällig 15.05.
	paidInvoice(t, st, false, "2026-03-02", "2026-03-03", 99999, 1900)
	if a.DueDate != "2026-03-15" {
		t.Fatalf("Fälligkeit %s", a.DueDate)
	}
	e, err := st.ExpectedIncome(day("2026-03-20"))
	if err != nil {
		t.Fatal(err)
	}
	if e.Count != 3 || e.Overdue != 11900 || e.Next30 != 23800 || e.Later != 35700 || e.NextDate != "2026-04-03" {
		t.Fatalf("%+v", e)
	}
}

func TestRecurringCosts(t *testing.T) {
	st := invoiceStore(t, true)
	for _, d := range []string{"2026-01-03", "2026-02-03", "2026-03-03"} {
		r := receipt(t, st, "expense", d, d, "software", 999, 0)
		st.db.Exec("UPDATE receipts SET supplier = 'WEBHOSTER AG' WHERE id = ?", r.ID)
	}
	r := receipt(t, st, "expense", "2026-03-10", "2026-03-10", "software", 5000, 0) // einmalig
	st.db.Exec("UPDATE receipts SET supplier = 'Einmal GmbH' WHERE id = ?", r.ID)
	list, err := st.RecurringCosts(day("2026-03-31"), true)
	if err != nil {
		t.Fatal(err)
	}
	// 3 × 9,99 = 29,97 in 12 Monaten → 2,4975 → 2,50 je Monat
	if len(list) != 1 || list[0].Label != "WEBHOSTER AG" || list[0].Total != 2997 || list[0].MonthlyCents != 250 || list[0].Months != 3 {
		t.Fatalf("%+v", list)
	}
}

func TestShiftYears(t *testing.T) {
	for _, c := range []struct {
		in       string
		years    int
		monthEnd bool
		want     string
	}{
		{"2028-02-29", -1, false, "2027-02-28"}, // nicht in den März rutschen
		{"2028-02-29", -1, true, "2027-02-28"},
		{"2027-02-28", 1, true, "2028-02-29"}, // Monatsletzter bleibt Monatsletzter
		{"2027-02-28", 1, false, "2028-02-28"},
		{"2024-02-29", 1, false, "2025-02-28"},
		{"2026-03-31", -1, true, "2025-03-31"},
		{"2026-04-30", -1, true, "2025-04-30"},
		{"2026-12-31", -1, false, "2025-12-31"},
		{"2026-06-15", -1, true, "2025-06-15"},
	} {
		if got := shiftYears(day(c.in), c.years, c.monthEnd).Format("2006-01-02"); got != c.want {
			t.Errorf("shiftYears(%s, %d, %v) = %s, erwartet %s", c.in, c.years, c.monthEnd, got, c.want)
		}
	}
}

// Februar im Schaltjahr gegen Februar im Vorjahr: Der 01.03. des Vorjahres gehört nicht dazu, der 29.02.
// umgekehrt schon (Februar 2025 gegen Februar 2024).
func TestBuildReportLeapYear(t *testing.T) {
	st := invoiceStore(t, false)
	paidInvoice(t, st, false, "2027-02-10", "2027-02-28", 10000, 1900) // im Vergleichsmonat
	paidInvoice(t, st, false, "2027-02-10", "2027-03-01", 20000, 1900) // schon März
	r, err := st.BuildReport(day("2028-02-01"), day("2028-02-29"), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.PrevFrom != "2027-02-01" || r.PrevTo != "2027-02-28" || r.PrevIncome != 10000 {
		t.Errorf("Vergleich Feb 2028: %s–%s, %d", r.PrevFrom, r.PrevTo, r.PrevIncome)
	}

	st = invoiceStore(t, false)
	paidInvoice(t, st, false, "2024-02-10", "2024-02-29", 30000, 1900)
	r, err = st.BuildReport(day("2025-02-01"), day("2025-02-28"), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.PrevTo != "2024-02-29" || r.PrevIncome != 30000 {
		t.Errorf("Vergleich Feb 2025: bis %s, %d", r.PrevTo, r.PrevIncome)
	}
	// im Jahresbericht landet der 29.02. des Vorjahres im Februar, nicht im März
	r, err = st.BuildReport(day("2025-01-01"), day("2025-12-31"), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.PrevIncome != 30000 || r.Buckets[1].PrevCum != 30000 || r.Buckets[0].PrevCum != 0 {
		t.Errorf("Jahr 2025, Vorjahr: %d, Jan %d, Feb %d", r.PrevIncome, r.Buckets[0].PrevCum, r.Buckets[1].PrevCum)
	}
}

// Zahlungsdauer zählt nur echte Zahlungen: Ausgebuchte Rechnungen (Forderungsausfall) wurden nie bezahlt.
func TestPayStatsIgnoreWriteOff(t *testing.T) {
	st := invoiceStore(t, false)
	paidInvoice(t, st, false, "2026-03-02", "2026-03-12", 10000, 1900) // 10 Tage, fällig nach 14 → pünktlich
	bad := paidInvoice(t, st, false, "2026-03-02", "", 10000, 1900)
	if _, err := st.WriteOff(bad.ID, "2026-03-04", "Insolvenz"); err != nil {
		t.Fatal(err)
	}
	r, err := st.BuildReport(day("2026-01-01"), day("2026-12-31"), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.InvoicesPaid != 1 || r.AvgPayDays != 10 || r.PaidOnTimePct != 100 {
		t.Errorf("Zahlungsdauer: %d Rechnungen, Ø %d Tage, %d %% pünktlich", r.InvoicesPaid, r.AvgPayDays, r.PaidOnTimePct)
	}
}
