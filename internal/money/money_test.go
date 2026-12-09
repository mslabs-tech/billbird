package money

import (
	"errors"
	"testing"
)

func TestParse(t *testing.T) {
	cases := map[string]int64{
		"1.234,56": 123456, "1234,56": 123456, "1234.56": 123456, "-12,5 €": -1250,
		"0,050": 5, "12,500": 1250, "12": 1200, "+3,10": 310, "12,00-": -1200, "1.234.567": 123456700,
	}
	for in, want := range cases {
		got, err := Parse(in, 2)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"0,005", "99,995", "1,001", "-0,009"} {
		if _, err := Parse(in, 2); err != ErrPrecision {
			t.Errorf("Parse(%q): %v; want ErrPrecision", in, err)
		}
	}
	// Bankdateien runden (kaufmännisch, auch negativ)
	if v, _ := ParseGerman("0,005", 2); v != 1 {
		t.Errorf("ParseGerman 0,005 = %d", v)
	}
	if v, _ := ParseGerman("-0,005", 2); v != -1 {
		t.Errorf("ParseGerman -0,005 = %d", v)
	}
	for in, want := range map[string]int64{"1.5": 1500, "2.500": 2500, "1.0000": 1000, "0.001": 1} {
		if v, err := ParseDecimalExact(in, 3); err != nil || v != want {
			t.Errorf("ParseDecimalExact(%q) = %d, %v", in, v, err)
		}
	}
	for _, in := range []string{"1.0005", "0.0001", "abc", ""} {
		if _, err := ParseDecimalExact(in, 3); err == nil {
			t.Errorf("ParseDecimalExact(%q) sollte fehlschlagen", in)
		}
	}
	for _, bad := range []string{"", "abc", "1,2,3", "--1"} {
		if _, err := Parse(bad, 2); err == nil {
			t.Errorf("Parse(%q) sollte fehlschlagen", bad)
		}
	}
}

func TestFormat(t *testing.T) {
	if s := EUR(123456789); s != "1.234.567,89 €" {
		t.Error(s)
	}
	if s := EUR(-5); s != "-0,05 €" {
		t.Error(s)
	}
	if s := FormatTrim(1500, 3); s != "1,5" {
		t.Error(s)
	}
	if s := Input(100000, 2); s != "1000" {
		t.Error(s)
	}
	if s := Rate(1900); s != "19 %" {
		t.Error(s)
	}
}

func TestTotals(t *testing.T) {
	lines := []Line{{1000, 10000, 1900, 0}, {2500, 333, 700, 0}, {1000, 1, 1900, 0}}
	net, tax, groups := Totals(lines, false, 0)
	// 100,00 + 8,33 (2,5*3,33=8,325 -> 8,33) + 0,01
	if net != 10834 {
		t.Fatalf("net %d", net)
	}
	// 19 % auf 100,01 = 19,0019 -> 19,00 ; 7 % auf 8,33 = 0,5831 -> 0,58
	if tax != 1958 || len(groups) != 2 || groups[0].RateBP != 1900 {
		t.Fatalf("tax %d groups %+v", tax, groups)
	}
	if _, tax, _ := Totals(lines, true, 0); tax != 0 {
		t.Fatal("Kleinunternehmer ohne Steuer")
	}
}

func TestNetFromGross(t *testing.T) {
	for _, g := range []int64{11900, 5000, 1, 99999, 2380} {
		n, exact := NetFromGross(g, 1900)
		if exact && GrossOf(n, 1900) != g {
			t.Errorf("%d: %d", g, n)
		}
	}
	if n, ok := NetFromGross(11900, 1900); n != 10000 || !ok {
		t.Error(n, ok)
	}
}

func TestRoundDiv(t *testing.T) {
	if RoundDiv(5, 10) != 1 || RoundDiv(-5, 10) != -1 || RoundDiv(4, 10) != 0 {
		t.Fail()
	}
}

// Mehrdeutiges und falsch Gruppiertes wird abgelehnt statt geraten.
func TestParseStrict(t *testing.T) {
	for in, want := range map[string]error{
		"1.234": ErrAmbiguous, "-2.000": ErrAmbiguous, "12.500": ErrAmbiguous,
		"1,234.56": ErrInvalid, "12.34,5": ErrInvalid, "1.2345,00": ErrInvalid, "1..234": ErrInvalid,
		"0.125": ErrPrecision, "1.2345": ErrPrecision,
		".": ErrInvalid, ",": ErrInvalid, "-": ErrInvalid, "1,2.3": ErrInvalid, "1.23.456": ErrInvalid,
	} {
		if _, err := Parse(in, 2); err != want {
			t.Errorf("Parse(%q): %v, erwartet %v", in, err, want)
		}
	}
	// eindeutig: Dezimalpunkt mit 1, 2 oder 4+ Stellen, führende Null, Tausender mit Komma
	for in, want := range map[string]int64{"1.5": 150, "1.25": 125, "0.120": 12, "1.2300": 123, "1.234,00": 123400, "1.000.000": 100000000} {
		if got, err := Parse(in, 2); err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v; erwartet %d", in, got, err, want)
		}
	}
	// Mengen (3 Nachkommastellen)
	if got, err := Parse("2,5", 3); err != nil || got != 2500 {
		t.Errorf("Menge 2,5 = %d, %v", got, err)
	}
}

func TestParseGerman(t *testing.T) {
	for in, want := range map[string]int64{
		"-2.000": -200000, "99": 9900, "-9": -900, "99,9": 9990, "1.234,56": 123456, "12.345.678,9": 1234567890, "0,01": 1,
	} {
		if got, err := ParseGerman(in, 2); err != nil || got != want {
			t.Errorf("ParseGerman(%q) = %d, %v; erwartet %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1.5", "1.23", "12.34,5", "1,234.56", "abc", ""} {
		if _, err := ParseGerman(bad, 2); err == nil {
			t.Errorf("ParseGerman(%q) sollte fehlschlagen", bad)
		}
	}
}

func TestParseDecimal(t *testing.T) {
	for in, want := range map[string]int64{
		"1234.56": 123456, "-0.5": -50, "100.000": 10000, "12": 1200, "0.005": 1, "-0.005": -1, "+7.1": 710, " 3.00 ": 300,
	} {
		if got, err := ParseDecimal(in, 2); err != nil || got != want {
			t.Errorf("ParseDecimal(%q) = %d, %v; erwartet %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1,5", "1.234.56", "1.234,56", "", "-", ".", "1e3", "12 €"} {
		if _, err := ParseDecimal(bad, 2); err == nil {
			t.Errorf("ParseDecimal(%q) sollte fehlschlagen", bad)
		}
	}
}

// Bruttopreise: Steuer wird je Satz aus der Bruttosumme herausgerechnet.
func TestTotalsGross(t *testing.T) {
	// 119,05 brutto zu 19 %: 119,05 × 19/119 = 19,008 → 19,01; netto 100,04
	net, tax, g, ln := TotalsGross([]Line{{QtyMilli: 1000, PriceCents: 11905, RateBP: 1900}}, false, 0)
	if net != 10004 || tax != 1901 || len(g) != 1 || g[0].Base != 10004 || g[0].Tax != 1901 || ln[0] != 10004 {
		t.Fatalf("119,05: %d/%d %+v %v", net, tax, g, ln)
	}
	// Bruttobeträge, die sich netto-basiert (Netto + gerundete Steuer) nicht erzeugen lassen,
	// bleiben mit Bruttopreisen centgenau; die Steuer weicht höchstens 1 Cent von Netto × Satz ab.
	unreachable := int64(0)
	for gr := int64(100); gr < 10000 && unreachable == 0; gr++ {
		if _, exact := NetFromGross(gr, 1900); !exact {
			unreachable = gr
		}
	}
	if unreachable == 0 {
		t.Fatal("kein unerreichbarer Bruttobetrag gefunden")
	}
	net, tax, _, _ = TotalsGross([]Line{{QtyMilli: 1000, PriceCents: unreachable, RateBP: 1900}}, false, 0)
	if net+tax != unreachable || abs(RoundDiv(net*1900, 10000)-tax) > 1 {
		t.Errorf("%d: netto %d + Steuer %d", unreachable, net, tax)
	}
	// zwei Positionen, zwei Sätze, Mengen: 3 × 9,99 = 29,97 (19 %), 2 × 10,70 = 21,40 (7 %)
	// 19 %: 29,97 × 19/119 = 4,7851 → 4,79, netto 25,18; Zeile 29,97/1,19 = 25,1849 → 25,18
	// 7 %: 21,40 × 7/107 = 1,4000 → 1,40, netto 20,00
	net, tax, g, ln = TotalsGross([]Line{{3000, 999, 1900, 0}, {2000, 1070, 700, 0}}, false, 0)
	if net != 4518 || tax != 619 || g[0].Base != 2518 || g[0].Tax != 479 || g[1].Base != 2000 || g[1].Tax != 140 || ln[0] != 2518 || ln[1] != 2000 {
		t.Fatalf("zwei Sätze: %d/%d %+v %v", net, tax, g, ln)
	}
	// Rundungsrest: drei Zeilen je 0,10 € zu 19 %: Summe 0,30 → Steuer 0,0479 → 0,05, netto 0,25;
	// Zeilen 0,10/1,19 = 0,084 → 0,08 je Zeile = 0,24 → 1 Cent Rest auf eine Zeile
	_, _, g, ln = TotalsGross([]Line{{1000, 10, 1900, 0}, {1000, 10, 1900, 0}, {1000, 10, 1900, 0}}, false, 0)
	if g[0].Base != 25 || g[0].Tax != 5 || ln[0]+ln[1]+ln[2] != 25 {
		t.Errorf("Rest: %+v %v", g, ln)
	}
	// Storno (negativ) symmetrisch, Kleinunternehmer: brutto = netto
	net, tax, _, ln = TotalsGross([]Line{{-1000, 11905, 1900, 0}}, false, 0)
	if net != -10004 || tax != -1901 || ln[0] != -10004 {
		t.Errorf("negativ: %d/%d", net, tax)
	}
	net, tax, _, _ = TotalsGross([]Line{{1000, 11905, 1900, 0}}, true, 0)
	if net != 11905 || tax != 0 {
		t.Errorf("Kleinunternehmer: %d/%d", net, tax)
	}
}

func TestMulDiv(t *testing.T) {
	cases := []struct{ a, b, c, want int64 }{
		{5, 1, 2, 3},   // 2,5 → 3
		{-5, 1, 2, -3}, // -2,5 → -3
		{5, -1, 2, -3}, // Vorzeichen im zweiten Faktor
		{5, 1, -2, -3}, // Vorzeichen im Teiler
		{7, 1, 3, 2},   // 2,33 → 2
		{8, 1, 3, 3},   // 2,67 → 3
		{0, 99, 7, 0},  // null
		{11900, 1900, 11900, 1900},
		// 1e12 × 1e12 ÷ 1e12 läuft in int64 über, MulDiv nicht
		{1_000_000_000_000, 1_000_000_000_000, 1_000_000_000_000, 1_000_000_000_000},
		{999_999_999_999, 190_000_000_000, 1_190_000_000_000, 159_663_865_546},
	}
	for _, c := range cases {
		if got := MulDiv(c.a, c.b, c.c); got != c.want {
			t.Errorf("MulDiv(%d, %d, %d) = %d, erwartet %d", c.a, c.b, c.c, got, c.want)
		}
	}
}

// Rabatte, von Hand gerechnet (kaufmännisch gerundet, halber Cent weg von null).
func TestTotalsDiscount(t *testing.T) {
	// Positionsrabatte, Nettopreise:
	//   3 × 99,99 = 299,97, 10 % = 29,997 → 30,00 → 269,97 (19 %)
	//   1 × 0,05, 50 % = 0,025 → 0,03 → 0,02 (19 %)
	//   2,5 × 3,33 = 8,325 → 8,33, 15 % = 1,2495 → 1,25 → 7,08 (7 %)
	lines := []Line{{3000, 9999, 1900, 1000}, {1000, 5, 1900, 5000}, {2500, 333, 700, 1500}}
	for k, want := range []int64{26997, 2, 708} {
		if got := lines[k].Amount(); got != want {
			t.Errorf("Zeile %d: %d, erwartet %d", k+1, got, want)
		}
	}
	// ohne Gesamtrabatt: 19 % auf 269,99 = 51,2981 → 51,30; 7 % auf 7,08 = 0,4956 → 0,50
	net, tax, g := Totals(lines, false, 0)
	if net != 27707 || tax != 5180 || g[0].Lines != 26999 || g[0].Allowance != 0 || g[0].Base != 26999 {
		t.Errorf("ohne Gesamtrabatt: %d/%d %+v", net, tax, g)
	}
	// 3 % auf die Gesamtsumme, je Satz:
	//   19 %: 269,99 × 3 % = 8,0997 → 8,10, Basis 261,89, Steuer 49,7591 → 49,76
	//    7 %:   7,08 × 3 % = 0,2124 → 0,21, Basis   6,87, Steuer  0,4809 →  0,48
	net, tax, g = Totals(lines, false, 300)
	if net != 26876 || tax != 5024 || net+tax != 31900 {
		t.Errorf("3 %%: %d/%d", net, tax)
	}
	if g[0] != (TaxGroup{RateBP: 1900, Base: 26189, Tax: 4976, Lines: 26999, Allowance: 810}) ||
		g[1] != (TaxGroup{RateBP: 700, Base: 687, Tax: 48, Lines: 708, Allowance: 21}) {
		t.Errorf("Gruppen: %+v", g)
	}
	// Storno: alle Mengen negativ → alles exakt negiert
	neg := make([]Line, len(lines))
	for k, l := range lines {
		l.QtyMilli = -l.QtyMilli
		neg[k] = l
	}
	if n, tx, _ := Totals(neg, false, 300); n != -26876 || tx != -5024 {
		t.Errorf("Storno: %d/%d", n, tx)
	}
	// Kleinunternehmer: eine Gruppe ohne Steuer; 277,07 × 3 % = 8,3121 → 8,31
	if n, tx, g := Totals(lines, true, 300); n != 26876 || tx != 0 || len(g) != 1 || g[0].Allowance != 831 {
		t.Errorf("Kleinunternehmer: %d/%d %+v", n, tx, g)
	}
	// 100 % Rabatt
	if a := (Line{1000, 5000, 1900, 10000}).Amount(); a != 0 {
		t.Errorf("100 %%: %d", a)
	}
}

func TestTotalsGrossDiscount(t *testing.T) {
	// Bruttopreise: 1 × 119,00 mit 10 % = 11,90 → 107,10 (19 %); 2 × 10,70 = 21,40 (7 %); 5 % auf alles
	//   19 %: 107,10 × 19/119 = 17,10 → netto vor Gesamtrabatt 90,00; Rabatt 5,355 → 5,36, Rest 101,74;
	//         Steuer 101,74 × 19/119 = 16,2442 → 16,24, Basis 85,50, Rabatt netto 4,50
	//    7 %:  21,40 × 7/107 = 1,40 → netto 20,00; Rabatt 1,07, Rest 20,33; Steuer 20,33 × 7/107 = 1,33,
	//         Basis 19,00, Rabatt netto 1,00
	net, tax, g, ln := TotalsGross([]Line{{1000, 11900, 1900, 1000}, {2000, 1070, 700, 0}}, false, 500)
	if net != 10450 || tax != 1757 || net+tax != 12207 {
		t.Errorf("Summen: %d/%d", net, tax)
	}
	if g[0] != (TaxGroup{RateBP: 1900, Base: 8550, Tax: 1624, Lines: 9000, Allowance: 450}) ||
		g[1] != (TaxGroup{RateBP: 700, Base: 1900, Tax: 133, Lines: 2000, Allowance: 100}) {
		t.Errorf("Gruppen: %+v", g)
	}
	// Zeilennetto summiert sich je Satz auf Lines (BR-CO-10)
	if ln[0] != 9000 || ln[1] != 2000 {
		t.Errorf("Zeilen: %v", ln)
	}
	// ohne Rabatt unverändert wie bisher
	if n, tx, _, _ := TotalsGross([]Line{{1000, 11905, 1900, 0}}, false, 0); n != 10004 || tx != 1901 {
		t.Errorf("ohne Rabatt: %d/%d", n, tx)
	}
}

// API-Eingaben ohne Rundung: lange Zahlen dürfen nicht intern überlaufen und dann als
// falscher Betrag oder mit irreführender Meldung enden.
func TestParseDecimalExactLimits(t *testing.T) {
	for in, want := range map[string]int64{
		"12.30": 1230, "-0.01": -1, "0.10000": 10, "999999999999999.99": 99999999999999999, "007.5": 750,
		"100000000000": 10000000000000, // lief früher intern über („zu viele Nachkommastellen“)
	} {
		if got, err := ParseDecimalExact(in, 2); err != nil || got != want {
			t.Errorf("ParseDecimalExact(%q) = %d, %v; erwartet %d", in, got, err, want)
		}
	}
	if _, err := ParseDecimalExact("1.005", 2); !errors.Is(err, ErrPrecision) {
		t.Errorf("1.005: %v, erwartet ErrPrecision", err)
	}
	// mehr als 15 Stellen vor dem Komma: ungültig statt übergelaufen
	for _, bad := range []string{"99999999999999999", "100000000000000000.5", "92233720368547758.07"} {
		if v, err := ParseDecimalExact(bad, 2); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseDecimalExact(%q) = %d, %v; erwartet ErrInvalid", bad, v, err)
		}
	}
	// Mengen (3 Nachkommastellen): 15 Stellen davor gehen, 16 nicht
	if v, err := ParseDecimalExact("123456789012345.678", 3); err != nil || v != 123456789012345678 {
		t.Errorf("Menge: %d, %v", v, err)
	}
	if _, err := ParseDecimalExact("1234567890123456", 3); !errors.Is(err, ErrInvalid) {
		t.Errorf("Menge zu lang: %v", err)
	}
}

// Doppeltes Minus („-12,00-“) ist kein Betrag, sondern ein Tippfehler.
func TestParseDoubleSign(t *testing.T) {
	for _, bad := range []string{"-12,00-", "-5-"} {
		if v, err := Parse(bad, 2); err == nil {
			t.Errorf("Parse(%q) = %d, sollte fehlschlagen", bad, v)
		}
		if v, err := ParseGerman(bad, 2); err == nil {
			t.Errorf("ParseGerman(%q) = %d, sollte fehlschlagen", bad, v)
		}
	}
	if v, err := ParseGerman("12,00-", 2); err != nil || v != -1200 {
		t.Errorf("12,00-: %d, %v", v, err)
	}
}
