package money

import (
	"testing"
)

// Fuzz-Tests: Die Startwerte laufen bei jedem `go test` mit, gezielt gefuzzt wird mit
//
//	go test -run=^$ -fuzz=FuzzParse -fuzztime=2m ./internal/money/
//
// Gefundene Fehlerfälle legt Go unter testdata/fuzz/ ab; sie werden eingecheckt und laufen dann immer mit.

// Grenzen wie in store.Invoice.Validate (store importiert money, daher hier nachgebildet).
const (
	fuzzMaxQtyMilli   = 1_000_000_000
	fuzzMaxPriceCents = 1_000_000_000
	fuzzMaxTotalCents = 1_000_000_000_000
)

// FuzzParse prüft alle Zahlenparser: kein Absturz, Ergebnis im sicheren Bereich, und jede eigene Ausgabe
// (Format, Input, Plain) wird wieder genau zum selben Wert gelesen.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"1.234,56", "1234,56", "1234.56", "-12 €", "12,00-", "-12,00-", "1.234", "1,234.56", "0,005", "+3",
		"999.999.999.999.999", "1e3", "", "-", ",", ".", "12.34.56", " 7,5 EUR ", "0.000", "١٢٣",
		"123456789012345678", "-0,00", "1'234,50", "12,345,67",
	} {
		for d := range uint8(5) {
			f.Add(s, d)
		}
	}
	f.Fuzz(func(t *testing.T, s string, dec uint8) {
		d := int(dec % 5) // 0–4 Nachkommastellen: Cent (2), Menge (3), Basispunkte (2)
		limit := pow10(18)
		parsers := []struct {
			name string
			fn   func(string, int) (int64, error)
		}{{"Parse", Parse}, {"ParseGerman", ParseGerman}, {"ParseDecimal", ParseDecimal}, {"ParseDecimalExact", ParseDecimalExact}}
		vals := map[string]int64{}
		for _, p := range parsers {
			v, err := p.fn(s, d)
			if err != nil {
				if v != 0 {
					t.Errorf("%s(%q, %d): Fehler %v, aber Wert %d", p.name, s, d, err, v)
				}
				continue
			}
			if v > limit || v < -limit {
				t.Errorf("%s(%q, %d) = %d außerhalb von ±10^18", p.name, s, d, v)
			}
			vals[p.name] = v
			roundTrip(t, v, d)
		}
		// Genaues Lesen ohne Rundung darf nie einen anderen Wert liefern als das Lesen mit Rundung.
		if e, ok := vals["ParseDecimalExact"]; ok && vals["ParseDecimal"] != e {
			t.Errorf("%q: ParseDecimalExact %d ≠ ParseDecimal %d", s, e, vals["ParseDecimal"])
		}
	})
}

// roundTrip: was Billbird selbst ausgibt, muss es wieder genau so einlesen.
func roundTrip(t *testing.T, v int64, d int) {
	t.Helper()
	// Parser erlauben höchstens 15 Vorkommastellen und 18 Stellen insgesamt.
	if abs(v) >= pow10(min(15, 18-d)+d) {
		return
	}
	if got, err := ParseGerman(Format(v, d), d); err != nil || got != v {
		t.Errorf("ParseGerman(Format(%d, %d) = %q) = %d, %v", v, d, Format(v, d), got, err)
	}
	if got, err := Parse(Input(v, d), d); err != nil || got != v {
		t.Errorf("Parse(Input(%d, %d) = %q) = %d, %v", v, d, Input(v, d), got, err)
	}
	if got, err := ParseDecimalExact(Plain(v, d), d); err != nil || got != v {
		t.Errorf("ParseDecimalExact(Plain(%d, %d) = %q) = %d, %v", v, d, Plain(v, d), got, err)
	}
}

// clamp bildet eine beliebige Zahl auf [-max, max] ab (bzw. [0, max] mit nonNeg).
func clamp(v, max int64, nonNeg bool) int64 {
	if nonNeg && v < 0 {
		v = -(v + 1) // auch für MinInt64 sicher
	}
	return v % (max + 1)
}

func fuzzLines(q1, p1, r1, d1, q2, p2, r2, d2, q3, p3 int64) []Line {
	return []Line{
		{QtyMilli: clamp(q1, fuzzMaxQtyMilli, false), PriceCents: clamp(p1, fuzzMaxPriceCents, false), RateBP: clamp(r1, 10000, true), DiscountBP: clamp(d1, 10000, true)},
		{QtyMilli: clamp(q2, fuzzMaxQtyMilli, false), PriceCents: clamp(p2, fuzzMaxPriceCents, false), RateBP: clamp(r2, 10000, true), DiscountBP: clamp(d2, 10000, true)},
		// dritte Position mit dem Steuersatz der ersten: zwei Positionen in einer Gruppe
		{QtyMilli: clamp(q3, fuzzMaxQtyMilli, false), PriceCents: clamp(p3, fuzzMaxPriceCents, false), RateBP: clamp(r1, 10000, true)},
	}
}

// shrink verkleinert die Preise, bis die Summe in den Grenzen liegt: Zufallszahlen lägen sonst fast immer
// darüber und der Fall würde nur übersprungen.
func shrink(lines []Line) {
	for !withinLimits(lines) {
		for i := range lines {
			lines[i].PriceCents /= 7
		}
	}
}

// withinLimits: Summe der Zeilenbeträge wie in store.Invoice.Validate begrenzt.
func withinLimits(lines []Line) bool {
	var sum int64
	for _, l := range lines {
		a := l.Amount()
		if abs(a) > fuzzMaxTotalCents {
			return false
		}
		sum += a
	}
	return abs(sum) <= fuzzMaxTotalCents
}

func negate(lines []Line) []Line {
	out := make([]Line, len(lines))
	for i, l := range lines {
		l.QtyMilli = -l.QtyMilli
		out[i] = l
	}
	return out
}

// halfCent: diffScaled/den liegt höchstens ½ von null entfernt, also höchstens ein halber Cent Abweichung.
func halfCent(diffScaled, den int64) bool { return 2*abs(diffScaled) <= den }

var totalsSeeds = [][10]int64{
	{1000, 10000, 1900, 0, 2000, 4999, 700, 0, 1000, 1}, // 100 € zu 19 %, 2 × 49,99 € zu 7 %
	{1000, 1, 1900, 5000, 1000, 1, 700, 3333, 1000, 1},  // halbe Cent
	{-1000, 11900, 1900, 0, 1000, 11900, 1900, 0, 0, 0}, // Storno in derselben Rechnung
	{333, 100, 1900, 0, 333, 100, 1900, 0, 334, 100},    // Drittel
	{1_000_000_000, 1_000_000_000, 10000, 10000, 1, 1, 0, 0, 1, 1},
	{1, 1, 0, 0, 1, 1, 0, 0, 1, 1},
}

// FuzzTotals prüft die Rechnungssummen mit Nettopreisen: Summen stimmen, Steuer und Rabatt je Steuersatz sind
// auf einen halben Cent genau, Kleinunternehmer zahlen keine Steuer, eine Stornorechnung ergibt genau das Negative.
func FuzzTotals(f *testing.F) {
	for _, s := range totalsSeeds {
		for _, small := range []bool{false, true} {
			f.Add(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9], int64(0), small)
			f.Add(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9], int64(1000), small)
		}
	}
	f.Fuzz(func(t *testing.T, q1, p1, r1, d1, q2, p2, r2, d2, q3, p3, disc int64, small bool) {
		lines := fuzzLines(q1, p1, r1, d1, q2, p2, r2, d2, q3, p3)
		disc = clamp(disc, 10000, true)
		shrink(lines)
		net, tax, groups := Totals(lines, small, disc)
		sums := map[int64]int64{}
		for _, l := range lines {
			r := l.RateBP
			if small {
				r = 0
			}
			sums[r] += l.Amount()
		}
		if len(groups) != len(sums) {
			t.Fatalf("%d Gruppen, erwartet %d", len(groups), len(sums))
		}
		var sumBase, sumTax int64
		for i, g := range groups {
			if i > 0 && groups[i-1].RateBP <= g.RateBP {
				t.Errorf("Gruppen nicht absteigend nach Steuersatz sortiert: %+v", groups)
			}
			if g.Lines != sums[g.RateBP] {
				t.Errorf("Gruppe %d: Lines %d, Summe der Positionen %d", g.RateBP, g.Lines, sums[g.RateBP])
			}
			if g.Base != g.Lines-g.Allowance {
				t.Errorf("Gruppe %d: Base %d ≠ Lines %d − Allowance %d", g.RateBP, g.Base, g.Lines, g.Allowance)
			}
			if !halfCent(g.Allowance*10000-g.Lines*disc, 10000) {
				t.Errorf("Gruppe %d: Rabatt %d auf %d bei %d bp mehr als ½ Cent daneben", g.RateBP, g.Allowance, g.Lines, disc)
			}
			if !halfCent(g.Tax*10000-g.Base*g.RateBP, 10000) {
				t.Errorf("Gruppe %d: Steuer %d auf %d mehr als ½ Cent daneben", g.RateBP, g.Tax, g.Base)
			}
			sumBase += g.Base
			sumTax += g.Tax
		}
		if net != sumBase || tax != sumTax {
			t.Errorf("net %d / tax %d ≠ Summe der Gruppen %d / %d", net, tax, sumBase, sumTax)
		}
		if small && tax != 0 {
			t.Errorf("Kleinunternehmer mit Steuer %d", tax)
		}
		sNet, sTax, _ := Totals(negate(lines), small, disc)
		if sNet != -net || sTax != -tax {
			t.Errorf("Storno: %d / %d, erwartet %d / %d", sNet, sTax, -net, -tax)
		}
	})
}

// FuzzTotalsGross prüft die Summen mit Bruttopreisen: Netto + Steuer ist centgenau der Bruttobetrag nach Rabatt,
// die Nettobeträge der Positionen ergeben genau die Gruppensumme, Storno ist exakt negativ.
func FuzzTotalsGross(f *testing.F) {
	for _, s := range totalsSeeds {
		for _, small := range []bool{false, true} {
			f.Add(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9], int64(0), small)
			f.Add(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9], int64(250), small)
		}
	}
	f.Fuzz(func(t *testing.T, q1, p1, r1, d1, q2, p2, r2, d2, q3, p3, disc int64, small bool) {
		lines := fuzzLines(q1, p1, r1, d1, q2, p2, r2, d2, q3, p3)
		disc = clamp(disc, 10000, true)
		shrink(lines)
		net, tax, groups, lineNets := TotalsGross(lines, small, disc)
		if len(lineNets) != len(lines) {
			t.Fatalf("%d Zeilenbeträge für %d Positionen", len(lineNets), len(lines))
		}
		rate := func(l Line) int64 {
			if small {
				return 0
			}
			return l.RateBP
		}
		gross, netSum := map[int64]int64{}, map[int64]int64{}
		for k, l := range lines {
			gross[rate(l)] += l.Amount()
			netSum[rate(l)] += lineNets[k]
		}
		var sumBase, sumTax int64
		for _, g := range groups {
			br := gross[g.RateBP]
			paid := g.Base + g.Tax // Brutto nach Rabatt
			if !halfCent((br-paid)*10000-br*disc, 10000) {
				t.Errorf("Gruppe %d: Brutto %d, nach %d bp Rabatt %d – mehr als ½ Cent daneben", g.RateBP, br, disc, paid)
			}
			if !halfCent(g.Tax*(10000+g.RateBP)-paid*g.RateBP, 10000+g.RateBP) {
				t.Errorf("Gruppe %d: Steuer %d aus Brutto %d mehr als ½ Cent daneben", g.RateBP, g.Tax, paid)
			}
			if netSum[g.RateBP] != g.Lines {
				t.Errorf("Gruppe %d: Zeilen netto %d ≠ Lines %d", g.RateBP, netSum[g.RateBP], g.Lines)
			}
			if g.Allowance != g.Lines-g.Base {
				t.Errorf("Gruppe %d: Allowance %d ≠ Lines %d − Base %d", g.RateBP, g.Allowance, g.Lines, g.Base)
			}
			if disc == 0 && g.Base+g.Tax != br {
				t.Errorf("Gruppe %d: ohne Rabatt Netto %d + Steuer %d ≠ Brutto %d", g.RateBP, g.Base, g.Tax, br)
			}
			sumBase += g.Base
			sumTax += g.Tax
		}
		if net != sumBase || tax != sumTax {
			t.Errorf("net %d / tax %d ≠ Summe der Gruppen %d / %d", net, tax, sumBase, sumTax)
		}
		if small && tax != 0 {
			t.Errorf("Kleinunternehmer mit Steuer %d", tax)
		}
		sNet, sTax, _, sLines := TotalsGross(negate(lines), small, disc)
		if sNet != -net || sTax != -tax {
			t.Errorf("Storno: %d / %d, erwartet %d / %d", sNet, sTax, -net, -tax)
		}
		for k := range lineNets {
			if sLines[k] != -lineNets[k] {
				t.Errorf("Storno Position %d: %d, erwartet %d", k+1, sLines[k], -lineNets[k])
			}
		}
	})
}

// FuzzNetFromGross: Das zurückgerechnete Netto ergibt den Bruttobetrag höchstens einen Cent daneben, und
// exact stimmt genau dann, wenn er centgenau getroffen wird.
func FuzzNetFromGross(f *testing.F) {
	for _, s := range [][2]int64{{11900, 1900}, {1, 1900}, {-11900, 1900}, {3, 10000}, {0, 700}, {10700, 700}, {fuzzMaxTotalCents, 10000}} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, gross, rate int64) {
		gross = clamp(gross, fuzzMaxTotalCents, false)
		rate = clamp(rate, 10000, true)
		net, exact := NetFromGross(gross, rate)
		diff := abs(GrossOf(net, rate) - gross)
		if diff > 1 || exact != (diff == 0) {
			t.Errorf("NetFromGross(%d, %d) = %d, %v; GrossOf = %d", gross, rate, net, exact, GrossOf(net, rate))
		}
	})
}

// FuzzMulDiv vergleicht MulDiv (rechnet mit big.Int) mit RoundDiv dort, wo a × b sicher in int64 passt.
func FuzzMulDiv(f *testing.F) {
	for _, s := range [][3]int64{{5, 1, 2}, {-5, 1, 2}, {5, -1, 2}, {7, 3, -2}, {1, 1, 3}, {2_000_000_000, 2_000_000_000, 7}} {
		f.Add(s[0], s[1], s[2])
	}
	f.Fuzz(func(t *testing.T, a, b, c int64) {
		a, b, c = clamp(a, 3_000_000_000, false), clamp(b, 3_000_000_000, false), clamp(c, 1<<40, false)
		if c == 0 {
			t.Skip()
		}
		if got, want := MulDiv(a, b, c), RoundDiv(a*b, c); got != want {
			t.Errorf("MulDiv(%d, %d, %d) = %d, RoundDiv = %d", a, b, c, got, want)
		}
		// halb weg von null: Vorzeichen symmetrisch
		if MulDiv(-a, b, c) != -MulDiv(a, b, c) {
			t.Errorf("MulDiv(%d, %d, %d) nicht symmetrisch", a, b, c)
		}
	})
}
