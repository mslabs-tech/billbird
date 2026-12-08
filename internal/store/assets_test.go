package store

import (
	"errors"
	"strings"
	"testing"
)

func assetReceipt(t *testing.T, st *Store, date, paid string, gross, tax int64, method string, life int, acquired, disposed string) *Receipt {
	t.Helper()
	r := &Receipt{Kind: "expense", Date: date, PaidAt: paid, Supplier: "Händler", Description: "Gerät", Category: "anlage",
		GrossCents: gross, TaxCents: tax, NetCents: gross - tax, AssetMethod: method, AssetLifeYears: life, AcquiredOn: acquired, DisposedOn: disposed}
	if err := st.SaveReceipt(r); err != nil {
		t.Fatal(err)
	}
	return r
}

type sched struct {
	year                                  int
	opening, addition, afa, disp, closing int64
}

func checkSchedule(t *testing.T, a Asset, want []sched) {
	t.Helper()
	got := a.Schedule()
	if len(got) != len(want) {
		t.Fatalf("%d Jahre statt %d: %+v", len(got), len(want), got)
	}
	var sum int64
	for i, w := range want {
		g := got[i]
		if g.Year != w.year || g.Opening != w.opening || g.Addition != w.addition || g.AfA != w.afa || g.Disposal != w.disp || g.Closing != w.closing {
			t.Errorf("Jahr %d: %+v, erwartet %+v", w.year, g, w)
		}
		sum += g.AfA + g.Disposal
	}
	if sum != a.Basis {
		t.Errorf("AfA + Restbuchwert = %d, Anschaffungskosten %d", sum, a.Basis)
	}
}

func asset(r *Receipt, small bool) Asset { return NewAsset(*r, small) }

// Lineare AfA monatsgenau: 2.000 € netto, 3 Jahre, angeschafft 15.07.2026.
// 2026: 6/36 von 2.000 = 333,33; bis Ende 2027 18/36 = 1.000,00; bis Ende 2028
// 30/36 = 1.666,666… → 1.666,67; 2029 Rest.
func TestAssetLinearMonths(t *testing.T) {
	st := invoiceStore(t, false)
	r := assetReceipt(t, st, "2026-07-15", "2026-07-20", 238000, 38000, AssetLinear, 3, "", "")
	checkSchedule(t, asset(r, false), []sched{
		{2026, 0, 200000, 33333, 0, 166667},
		{2027, 166667, 0, 66667, 0, 100000},
		{2028, 100000, 0, 66667, 0, 33333},
		{2029, 33333, 0, 33333, 0, 0},
	})
}

// Anschaffung im Dezember: nur ein Monat im ersten Jahr, die Laufzeit reicht in
// ein sechstes Kalenderjahr. 1.234,57 € über 5 Jahre (60 Monate):
// bis 12/2026: 1/60 → 20,5761… = 20,58; 13/60 → 267,49; 25/60 → 514,40;
// 37/60 → 761,32; 49/60 → 1.008,23; Rest 2031: 226,34.
func TestAssetDecemberAndRounding(t *testing.T) {
	st := invoiceStore(t, false)
	r := assetReceipt(t, st, "2026-12-01", "2026-12-01", 146914, 23457, AssetLinear, 5, "", "")
	checkSchedule(t, asset(r, false), []sched{
		{2026, 0, 123457, 2058, 0, 121399},
		{2027, 121399, 0, 24691, 0, 96708},
		{2028, 96708, 0, 24691, 0, 72017},
		{2029, 72017, 0, 24692, 0, 47325},
		{2030, 47325, 0, 24691, 0, 22634},
		{2031, 22634, 0, 22634, 0, 0},
	})
}

// Ein Jahr Nutzungsdauer (z. B. Computer): zeitanteilig nach § 7 Abs. 1 Satz 4 EStG.
// 1.200 €, angeschafft 01.09.2026: 2026 4/12 = 400 €, 2027 800 €.
func TestAssetOneYear(t *testing.T) {
	st := invoiceStore(t, false)
	r := assetReceipt(t, st, "2026-08-25", "2026-08-25", 142800, 22800, AssetLinear, 1, "2026-09-01", "")
	checkSchedule(t, asset(r, false), []sched{
		{2026, 0, 120000, 40000, 0, 80000},
		{2027, 80000, 0, 80000, 0, 0},
	})
}

// Schaltjahr: Anschaffung am 29.02.2028 zählt ab Februar (11 Monate).
// 3.600 € über 3 Jahre: 11/36 = 1.100 €.
func TestAssetLeapDay(t *testing.T) {
	st := invoiceStore(t, false)
	r := assetReceipt(t, st, "2028-02-29", "", 428400, 68400, AssetLinear, 3, "", "")
	checkSchedule(t, asset(r, false), []sched{
		{2028, 0, 360000, 110000, 0, 250000},
		{2029, 250000, 0, 120000, 0, 130000},
		{2030, 130000, 0, 120000, 0, 10000},
		{2031, 10000, 0, 10000, 0, 0},
	})
}

// Abgang: AfA bis einschließlich des Abgangsmonats, Rest als Restbuchwert.
// 2.000 €, 3 Jahre, ab 07/2026, Verkauf 10.03.2027: bis 03/2027 9/36 = 500 €.
func TestAssetDisposal(t *testing.T) {
	st := invoiceStore(t, false)
	r := assetReceipt(t, st, "2026-07-15", "2026-07-20", 238000, 38000, AssetLinear, 3, "", "2027-03-10")
	checkSchedule(t, asset(r, false), []sched{
		{2026, 0, 200000, 33333, 0, 166667},
		{2027, 166667, 0, 16667, 150000, 0},
	})
	// Abgang im Anschaffungsjahr: 07–09/2026 = 3/36 → 166,67, Rest 1.833,33
	r2 := assetReceipt(t, st, "2026-07-15", "2026-07-20", 238000, 38000, AssetLinear, 3, "", "2026-09-30")
	checkSchedule(t, asset(r2, false), []sched{{2026, 0, 200000, 16667, 183333, 0}})
}

// Sammelposten: je ein Fünftel ab dem Anschaffungsjahr, unabhängig vom Monat und
// vom Abgang. 999,99 €: 200,00 / 200,00 / 199,99 / 200,00 / 200,00 (kumuliert gerundet).
func TestAssetPool(t *testing.T) {
	st := invoiceStore(t, false)
	r := assetReceipt(t, st, "2026-11-20", "2026-11-20", 118999, 19000, AssetPool, 0, "", "2027-05-01")
	a := asset(r, false)
	if a.AssetLifeYears != 5 {
		t.Errorf("Nutzungsdauer Sammelposten %d", a.AssetLifeYears)
	}
	checkSchedule(t, a, []sched{
		{2026, 0, 99999, 20000, 0, 79999},
		{2027, 79999, 0, 20000, 0, 59999},
		{2028, 59999, 0, 19999, 0, 40000},
		{2029, 40000, 0, 20000, 0, 20000},
		{2030, 20000, 0, 20000, 0, 0},
	})
}

// Kleinunternehmer: Anschaffungskosten sind brutto (keine abziehbare Vorsteuer).
func TestAssetSmallBusinessGross(t *testing.T) {
	st := invoiceStore(t, true)
	r := assetReceipt(t, st, "2026-01-10", "2026-01-10", 119000, 19000, AssetLinear, 2, "", "")
	checkSchedule(t, asset(r, true), []sched{
		{2026, 0, 119000, 59500, 0, 59500},
		{2027, 59500, 0, 59500, 0, 0},
	})
}

func TestAssetValidation(t *testing.T) {
	st := invoiceStore(t, false)
	bad := []struct {
		name string
		r    Receipt
	}{
		{"Nutzungsdauer zu lang", Receipt{AssetMethod: AssetLinear, AssetLifeYears: 51}},
		{"Nutzungsdauer negativ", Receipt{AssetMethod: AssetLinear, AssetLifeYears: -1}},
		{"Abgang vor Anschaffung", Receipt{AssetMethod: AssetLinear, AssetLifeYears: 3, DisposedOn: "2026-06-30"}},
		{"Abgang vor abweichender Anschaffung", Receipt{AssetMethod: AssetLinear, AssetLifeYears: 3, AcquiredOn: "2026-08-01", DisposedOn: "2026-07-31"}},
		{"Datum ungültig", Receipt{AssetMethod: AssetLinear, AssetLifeYears: 3, AcquiredOn: "2026-13-01"}},
		{"Methode unbekannt", Receipt{AssetMethod: "degressiv", AssetLifeYears: 3}},
	}
	for _, c := range bad {
		r := c.r
		r.Kind, r.Date, r.Supplier, r.Category, r.GrossCents, r.TaxCents, r.NetCents = "expense", "2026-07-01", "X", "anlage", 119000, 19000, 100000
		var ve ValidationError
		if err := st.SaveReceipt(&r); !errors.As(err, &ve) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// Sammelposten außerhalb 250,01–1.000 €: speicherbar, aber ohne AfA mit Hinweis
	for _, net := range []int64{25000, 100001} {
		r := assetReceipt(t, st, "2026-03-01", "", net, 0, AssetPool, 0, "", "")
		if a := asset(r, false); a.Problem == "" || a.Schedule() != nil {
			t.Errorf("Sammelposten %d ohne Hinweis", net)
		}
	}
	for _, net := range []int64{25001, 100000} {
		r := assetReceipt(t, st, "2026-03-01", "", net, 0, AssetPool, 0, "", "")
		if a := asset(r, false); a.Problem != "" {
			t.Errorf("Sammelposten %d: %s", net, a.Problem)
		}
	}
	// Wechsel in eine normale Kategorie löscht die Angaben zur Abschreibung
	r := assetReceipt(t, st, "2026-03-01", "", 119000, 19000, AssetLinear, 3, "2026-03-05", "")
	r.Category = "software"
	if err := st.SaveReceipt(r); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Receipt(r.ID)
	if got.AssetMethod != "" || got.AssetLifeYears != 0 || got.AcquiredOn != "" {
		t.Errorf("Angaben nicht gelöscht: %+v", got)
	}
}

// EÜR: AfA hängt an der Anschaffung, nicht an der Zahlung; die Vorsteuer zählt bei Zahlung.
func TestEURDepreciation(t *testing.T) {
	st := invoiceStore(t, false)
	// 2.000 € netto, 3 Jahre, geliefert 07/2026, bezahlt erst 01/2027
	assetReceipt(t, st, "2026-07-15", "2027-01-05", 238000, 38000, AssetLinear, 3, "", "")
	// Sammelposten 600 € (2026: 120 €)
	assetReceipt(t, st, "2026-11-20", "2026-11-20", 71400, 11400, AssetPool, 0, "", "")
	// Altgerät aus 2024, 1.200 € über 3 Jahre ab 01/2024, Verkauf 06/2026:
	// bis 12/2025 24/36 = 800 €; bis 06/2026 30/36 = 1.000 € → AfA 200 €, Restbuchwert 200 €
	assetReceipt(t, st, "2024-01-10", "2024-01-10", 142800, 22800, AssetLinear, 3, "", "2026-06-15")
	// ohne Nutzungsdauer: keine AfA, Prüfliste
	assetReceipt(t, st, "2026-05-01", "2026-05-01", 59500, 9500, AssetLinear, 0, "", "")
	// GWG über 800 € netto: Hinweis
	receipt(t, st, "expense", "2026-04-01", "2026-04-01", "gwg", 107100, 17100)

	e, err := st.EUR("2026", false)
	if err != nil {
		t.Fatal(err)
	}
	line := func(key string) EURLine {
		for _, l := range e.Expenses {
			if l.Key == key {
				return l
			}
		}
		return EURLine{}
	}
	if l := line("afa"); l.Cents != 33333+20000 || l.Count != 2 || len(l.Details) != 2 {
		t.Errorf("AfA %+v", l)
	}
	if l := line("sammelposten"); l.Cents != 12000 || l.Count != 1 {
		t.Errorf("Sammelposten %+v", l)
	}
	if l := line("restbuchwert"); l.Cents != 20000 || l.Count != 1 {
		t.Errorf("Restbuchwert %+v", l)
	}
	if l := line("anlage"); l.Cents != 0 {
		t.Errorf("Anlagegut als Ausgabe: %+v", l)
	}
	// Vorsteuer 2026: Sammelposten 114 + Gerät ohne Nutzungsdauer 95 + GWG 171 (das 2026 gelieferte Gerät ist erst 2027 bezahlt)
	if l := line("vorsteuer"); l.Cents != 11400+9500+17100 {
		t.Errorf("Vorsteuer %+v", l)
	}
	// Ausgaben: AfA 533,33 + Sammelposten 120 + Restbuchwert 200 + GWG 900 + Vorsteuer 380
	if want := int64(53333 + 12000 + 20000 + 90000 + 38000); e.ExpenseTotal != want {
		t.Errorf("Ausgaben %d, erwartet %d", e.ExpenseTotal, want)
	}
	if len(e.AssetsMissing) != 1 || e.AssetCount != 3 {
		t.Errorf("fehlend %d, Anlagen %d", len(e.AssetsMissing), e.AssetCount)
	}
	if !hasNote(e.AssetNotes, "über 800 €") {
		t.Errorf("Hinweis GWG fehlt: %v", e.AssetNotes)
	}
	// 2027: AfA 666,67 + 120, Vorsteuer 380 für das 2026 gelieferte Gerät
	e27, _ := st.EUR("2027", false)
	var afa, pool, vst int64
	for _, l := range e27.Expenses {
		switch l.Key {
		case "afa":
			afa = l.Cents
		case "sammelposten":
			pool = l.Cents
		case "vorsteuer":
			vst = l.Cents
		}
	}
	if afa != 66667 || pool != 12000 || vst != 38000 {
		t.Errorf("2027: AfA %d, Sammelposten %d, Vorsteuer %d", afa, pool, vst)
	}
}

// Wahlrecht einheitlich je Jahr: Sammelposten und lineare AfA für Güter von 250,01 bis
// 1.000 € bzw. sofort abgezogene GWG über 250 € im selben Jahr ergeben Hinweise.
func TestAssetPoolUniformNote(t *testing.T) {
	st := invoiceStore(t, false)
	assetReceipt(t, st, "2026-02-01", "", 59500, 9500, AssetPool, 0, "", "")
	assetReceipt(t, st, "2026-03-01", "", 71400, 11400, AssetLinear, 3, "", "")
	receipt(t, st, "expense", "2026-04-01", "2026-04-01", "gwg", 47600, 7600) // 400 € sofort
	reg, err := st.AssetRegister("2026", false)
	if err != nil {
		t.Fatal(err)
	}
	if !hasNote(reg.Notes, "einheitlich") || !hasNote(reg.Notes, "gehören sie in den Sammelposten") {
		t.Errorf("Hinweise: %v", reg.Notes)
	}
	if reg.Total.Addition != 50000+60000 || len(reg.Rows) != 2 {
		t.Errorf("Verzeichnis: %+v", reg.Total)
	}
	// ohne Sammelposten im Jahr: kein Hinweis
	reg25, _ := st.AssetRegister("2025", false)
	if len(reg25.Notes) != 0 || len(reg25.Rows) != 0 {
		t.Errorf("2025: %+v", reg25)
	}
}

func hasNote(notes []string, s string) bool {
	for _, n := range notes {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}
