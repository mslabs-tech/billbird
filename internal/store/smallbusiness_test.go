package store

import (
	"strings"
	"testing"
	"time"
)

func TestSmallBusinessTimeline(t *testing.T) {
	tl := SmallBusinessTimeline{Base: true, Changes: []SmallBusinessChange{
		{From: "2026-01-01", SmallBusiness: false},
		{From: "2028-07-15", SmallBusiness: true},
	}}
	for d, want := range map[string]bool{
		"2020-01-01": true, "2025-12-31": true, "2026-01-01": false, "2026-01-01T10:00:00Z": false,
		"2028-07-14": false, "2028-07-15": true, "2030-01-01": true,
	} {
		if got := tl.At(d); got != want {
			t.Errorf("At(%s) = %v", d, got)
		}
	}
	for y, want := range map[string][2]bool{"2025": {true, false}, "2026": {false, true}, "2027": {false, true}, "2028": {true, true}, "2029": {true, false}} {
		if s, r := tl.InYear(y); s != want[0] || r != want[1] {
			t.Errorf("InYear(%s) = %v %v", y, s, r)
		}
	}
	p := tl.Periods()
	if len(p) != 3 || p[0] != (SmallBusinessPeriod{"", "2025-12-31", true}) || p[1] != (SmallBusinessPeriod{"2026-01-01", "2028-07-14", false}) ||
		p[2] != (SmallBusinessPeriod{"2028-07-15", "", true}) {
		t.Errorf("Zeiträume: %+v", p)
	}
	// ohne Wechsel: ein Zeitraum für alles
	if p := (SmallBusinessTimeline{Base: false}).Periods(); len(p) != 1 || p[0].SmallBusiness {
		t.Errorf("ohne Wechsel: %+v", p)
	}
	// Wechsel am 01.03. im Schaltjahr: Vortag 29.02.
	if p := (SmallBusinessTimeline{Changes: []SmallBusinessChange{{From: "2028-03-01", SmallBusiness: true}}}).Periods(); p[0].To != "2028-02-29" {
		t.Errorf("Schaltjahr: %+v", p)
	}
}

func TestSmallBusinessChanges(t *testing.T) {
	st := invoiceStore(t, true)
	tl, _ := st.SmallBusinessTimeline()
	if len(tl.Changes) != 0 || !tl.Base || !tl.At("2001-01-01") {
		t.Fatalf("ohne Wechsel: %+v", tl)
	}
	for name, c := range map[string]struct {
		from  string
		small bool
	}{"Datum": {"2026-13-01", false}, "leer": {"", false}, "zu früh": {"1999-12-31", false}} {
		if err := st.AddSmallBusinessChange(c.from, c.small); err == nil || !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Wechsel nachtragen: Regelbesteuerung ab 01.01.2026 (davor Kleinunternehmer)
	if err := st.AddSmallBusinessChange("2026-01-01", false); err != nil {
		t.Fatal(err)
	}
	if set, _ := st.Settings(); set.SmallBusiness {
		t.Error("heute noch Kleinunternehmer")
	}
	if v, _ := st.SmallBusinessAt("2025-12-31"); !v {
		t.Error("31.12.2025 nicht Kleinunternehmer")
	}
	// gleicher Status nochmal, früheres Datum, gleiches Datum: abgelehnt
	if err := st.AddSmallBusinessChange("2026-06-01", false); err == nil || !strings.Contains(err.Error(), "gilt bereits") {
		t.Errorf("ohne Änderung: %v", err)
	}
	for _, d := range []string{"2025-06-01", "2026-01-01"} {
		if err := st.AddSmallBusinessChange(d, true); err == nil || !strings.Contains(err.Error(), "nach dem letzten Wechsel") {
			t.Errorf("%s: %v", d, err)
		}
	}
	// vorgemerkter Wechsel: gilt erst ab dem Tag, heute bleibt Regelbesteuerung
	future := time.Now().In(Loc).AddDate(0, 2, 0).Format("2006-01-02")
	if err := st.AddSmallBusinessChange(future, true); err != nil {
		t.Fatal(err)
	}
	if set, _ := st.Settings(); set.SmallBusiness {
		t.Error("vorgemerkter Wechsel gilt schon heute")
	}
	// Einstellungen speichern ändert den Status nicht an den Wechseln vorbei
	set, _ := st.Settings()
	set.SmallBusiness = true
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if set, _ := st.Settings(); set.SmallBusiness {
		t.Error("SaveSettings hat den Status geändert")
	}
	// nur der letzte lässt sich löschen
	if c, err := st.DeleteLastSmallBusinessChange(); err != nil || c.From != future {
		t.Fatalf("löschen: %v %+v", err, c)
	}
	if c, err := st.DeleteLastSmallBusinessChange(); err != nil || c.From != "2026-01-01" {
		t.Fatalf("löschen: %v %+v", err, c)
	}
	// alle gelöscht: wieder die Einstellung für alle Zeiträume, und zwar der Stand vor dem ersten Wechsel
	if set, _ := st.Settings(); !set.SmallBusiness {
		t.Error("nach dem Löschen nicht wieder Kleinunternehmer")
	}
	if v, _ := st.SmallBusinessAt("2027-01-01"); !v {
		t.Error("2027 nach dem Löschen")
	}
	if _, err := st.DeleteLastSmallBusinessChange(); err == nil || !isValidation(err) {
		t.Errorf("ohne Wechsel löschen: %v", err)
	}
}

// Formular: Ersteinrichtung ändert einfach die Einstellung; sobald es Belege gibt, wird ein Wechsel eingetragen.
func TestSetSmallBusiness(t *testing.T) {
	st := invoiceStore(t, false)
	if changed, err := st.SetSmallBusiness(true, ""); err != nil || changed {
		t.Fatalf("Ersteinrichtung: %v %v", changed, err)
	}
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	if tl, _ := st.SmallBusinessTimeline(); len(tl.Changes) != 0 || !tl.At("2020-01-01") {
		t.Fatalf("Ersteinrichtung: %+v", tl)
	}
	receipt(t, st, "expense", "2026-02-01", "2026-02-01", "software", 11900, 1900)
	if changed, err := st.SetSmallBusiness(true, ""); err != nil || changed {
		t.Errorf("unverändert: %v %v", changed, err)
	}
	if changed, err := st.SetSmallBusiness(false, ""); err != nil || !changed {
		t.Fatalf("Wechsel ab heute: %v %v", changed, err)
	}
	tl, _ := st.SmallBusinessTimeline()
	if len(tl.Changes) != 1 || tl.Changes[0].From != Today() || tl.Changes[0].SmallBusiness || !tl.At("2026-02-01") {
		t.Errorf("Wechsel: %+v", tl)
	}
	// mit Datum, das am Status nichts ändert: Fehler statt stillschweigend nichts
	if _, err := st.SetSmallBusiness(false, time.Now().In(Loc).AddDate(0, 0, 3).Format("2006-01-02")); err == nil || !strings.Contains(err.Error(), "gilt bereits") {
		t.Errorf("gleicher Status: %v", err)
	}
}

// 2025 Kleinunternehmer, ab 01.01.2026 Regelbesteuerung. Jedes Jahr rechnet mit seinem Status, auch nachdem
// umgestellt ist. Alle Werte von Hand gerechnet.
func TestEURAcrossSmallBusinessChange(t *testing.T) {
	st := invoiceStore(t, true)
	// --- 2025 als Kleinunternehmer ---
	paidInvoice(t, st, true, "2025-05-01", "2025-05-10", 100000, 1900) // 1.000,00 ohne USt
	late := paidInvoice(t, st, true, "2025-12-15", "", 30000, 1900)    // 300,00, bezahlt erst 2026
	receipt(t, st, "expense", "2025-06-01", "2025-06-01", "software", 11900, 1900)
	// Anlagegut 01.07.2025, 2.380,00 brutto (380,00 USt nicht abziehbar), 3 Jahre linear
	assetReceipt(t, st, "2025-07-01", "2025-07-01", 238000, 38000, "linear", 3, "", "")

	// Umstellung zum Jahreswechsel, nachgetragen
	if err := st.AddSmallBusinessChange("2026-01-01", false); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPaid(late.ID, "2026-01-05"); err != nil {
		t.Fatal(err)
	}
	// --- 2026 mit Umsatzsteuer ---
	paidInvoice(t, st, false, "2026-02-02", "2026-02-10", 50000, 1900) // 500,00 + 95,00
	receipt(t, st, "expense", "2026-03-01", "2026-03-01", "software", 11900, 1900)

	line := func(ls []EURLine, key string) (int64, bool) {
		for _, l := range ls {
			if l.Key == key {
				return l.Cents, true
			}
		}
		return 0, false
	}

	// 2025: brutto, keine Vorsteuer. AfA auf 2.380,00: 6 von 36 Monaten = 396,666… → 396,67
	e, err := st.EUR("2025")
	if err != nil {
		t.Fatal(err)
	}
	if !e.SmallBusiness || e.Mixed || e.ModeMismatch != 0 {
		t.Errorf("2025: KU %v, gemischt %v, Abweichungen %d", e.SmallBusiness, e.Mixed, e.ModeMismatch)
	}
	if v, ok := line(e.Income, posRevenueSmall); !ok || v != 100000 || e.Income[0].Key != posRevenueSmall {
		t.Errorf("2025 Erlöse KU: %d %v", v, ok)
	}
	if _, ok := line(e.Income, "ust"); ok {
		t.Error("2025 mit Umsatzsteuerzeile")
	}
	if _, ok := line(e.Expenses, "vorsteuer"); ok {
		t.Error("2025 mit Vorsteuerzeile")
	}
	if v, _ := line(e.Expenses, "software"); v != 11900 {
		t.Errorf("2025 Software: %d", v)
	}
	if v, _ := line(e.Expenses, "afa"); v != 39667 {
		t.Errorf("2025 AfA: %d", v)
	}
	if e.IncomeTotal != 100000 || e.ExpenseTotal != 51567 || e.Profit != 48433 {
		t.Errorf("2025: %d − %d = %d", e.IncomeTotal, e.ExpenseTotal, e.Profit)
	}

	// 2026: Rechnung aus 2025 (KU) brutto in eigener Zeile, neue Rechnung netto + USt, Vorsteuer.
	// AfA weiter auf 2.380,00: bis Ende 2026 18/36 = 1.190,00, davon 2026: 1.190,00 − 396,67 = 793,33
	e, err = st.EUR("2026")
	if err != nil {
		t.Fatal(err)
	}
	if e.SmallBusiness || e.Mixed || e.ModeMismatch != 0 {
		t.Errorf("2026: KU %v, gemischt %v, Abweichungen %d", e.SmallBusiness, e.Mixed, e.ModeMismatch)
	}
	keys := []string{}
	for _, l := range e.Income {
		keys = append(keys, l.Key)
	}
	if strings.Join(keys, ",") != posRevenueSmall+","+PosRevenue+",ust" {
		t.Errorf("2026 Einnahmezeilen: %v", keys)
	}
	if v, _ := line(e.Income, posRevenueSmall); v != 30000 {
		t.Errorf("2026 KU-Erlöse: %d", v)
	}
	if v, _ := line(e.Income, PosRevenue); v != 50000 {
		t.Errorf("2026 Erlöse: %d", v)
	}
	if v, _ := line(e.Income, "ust"); v != 9500 {
		t.Errorf("2026 USt: %d", v)
	}
	if v, _ := line(e.Expenses, "software"); v != 10000 {
		t.Errorf("2026 Software: %d", v)
	}
	if v, _ := line(e.Expenses, "vorsteuer"); v != 1900 {
		t.Errorf("2026 Vorsteuer: %d", v)
	}
	if v, _ := line(e.Expenses, "afa"); v != 79333 {
		t.Errorf("2026 AfA: %d", v)
	}
	// Einnahmen 300 + 500 + 95 = 895,00; Ausgaben 100 + 793,33 + 19 = 912,33
	if e.IncomeTotal != 89500 || e.ExpenseTotal != 91233 || e.Profit != -1733 {
		t.Errorf("2026: %d − %d = %d", e.IncomeTotal, e.ExpenseTotal, e.Profit)
	}

	// Anlageverzeichnis 2025: Anschaffungskosten brutto
	reg, err := st.AssetRegister("2025")
	if err != nil || len(reg.Rows) != 1 || reg.Rows[0].Basis != 238000 || len(reg.Notes) != 0 {
		t.Errorf("Anlageverzeichnis: %v %+v", err, reg)
	}

	// Auswertungen wie die EÜR: 2025 alles brutto, 2026 je Vorgang
	r, err := st.BuildReport(day("2025-01-01"), day("2025-12-31"))
	if err != nil || r.Income != 100000 || r.Expense != 11900 {
		t.Errorf("Auswertung 2025: %v %d/%d", err, r.Income, r.Expense)
	}
	r, err = st.BuildReport(day("2026-01-01"), day("2026-12-31"))
	if err != nil || r.Income != 80000 || r.Expense != 10000 || r.PrevIncome != 100000 || r.PrevExpense != 11900 {
		t.Errorf("Auswertung 2026: %v %d/%d, Vorjahr %d/%d", err, r.Income, r.Expense, r.PrevIncome, r.PrevExpense)
	}
}

// Wechsel mitten im Jahr (Grenze von 100.000 € überschritten): ein Jahr mit beiden Zeilen, Belege nach ihrem Datum.
func TestEURMixedYear(t *testing.T) {
	st := invoiceStore(t, true)
	paidInvoice(t, st, true, "2025-03-03", "2025-03-10", 40000, 1900)              // 400,00 KU
	receipt(t, st, "expense", "2025-04-01", "2025-04-01", "software", 11900, 1900) // vor dem Wechsel: 119,00
	if err := st.AddSmallBusinessChange("2025-09-15", false); err != nil {
		t.Fatal(err)
	}
	paidInvoice(t, st, false, "2025-10-01", "2025-10-08", 20000, 1900)             // 200,00 + 38,00
	receipt(t, st, "expense", "2025-11-03", "2025-11-03", "software", 23800, 3800) // danach: 200,00 + 38,00 Vorsteuer
	e, err := st.EUR("2025")
	if err != nil {
		t.Fatal(err)
	}
	if e.SmallBusiness || !e.Mixed || e.ModeMismatch != 0 {
		t.Errorf("KU %v, gemischt %v, Abweichungen %d", e.SmallBusiness, e.Mixed, e.ModeMismatch)
	}
	want := map[string]int64{posRevenueSmall: 40000, PosRevenue: 20000, "ust": 3800}
	for _, l := range e.Income {
		if l.Cents != want[l.Key] {
			t.Errorf("Einnahmen %s: %d", l.Key, l.Cents)
		}
		delete(want, l.Key)
	}
	if len(want) != 0 {
		t.Errorf("fehlende Zeilen: %v", want)
	}
	var sw, vst int64
	for _, l := range e.Expenses {
		switch l.Key {
		case "software":
			sw = l.Cents
		case "vorsteuer":
			vst = l.Cents
		}
	}
	// Software 119,00 (brutto, vor dem Wechsel) + 200,00 (netto) = 319,00; Vorsteuer 38,00
	if sw != 31900 || vst != 3800 || e.Profit != 40000+20000+3800-31900-3800 {
		t.Errorf("Software %d, Vorsteuer %d, Gewinn %d", sw, vst, e.Profit)
	}
	// Eine Rechnung, die nicht zum Zeitraum passt (KU-Rechnung nach dem Wechsel), wird gemeldet
	st.db.Exec("DELETE FROM small_business_changes")
	if err := st.AddSmallBusinessChange("2025-12-01", false); err != nil {
		t.Fatal(err)
	}
	if e, _ := st.EUR("2025"); e.ModeMismatch != 1 {
		t.Errorf("Abweichung: %d", e.ModeMismatch)
	}
}
