package tax

import "testing"

// Erwartungswerte unabhängig vom Code mit exakten Brüchen direkt aus den Formeln des
// § 32a Abs. 1 EStG berechnet (2025: Steuerfortentwicklungsgesetz, 2026: geltende Fassung);
// geprüft sind alle Zonengrenzen jeweils auf beiden Seiten.
func TestIncomeTax(t *testing.T) {
	cases := []struct {
		year      int
		zvE, want int64
	}{
		{2025, 0, 0}, {2025, 12096, 0}, {2025, 12097, 0}, {2025, 15000, 485}, {2025, 17443, 1015}, {2025, 17444, 1015},
		{2025, 30000, 4303}, {2025, 50000, 10691}, {2025, 68480, 17849}, {2025, 68481, 17850}, {2025, 100000, 31088},
		{2025, 277825, 105774}, {2025, 277826, 105775}, {2025, 500000, 205753},
		{2026, 0, 0}, {2026, 12348, 0}, {2026, 12349, 0}, {2026, 15000, 435}, {2026, 17799, 1034}, {2026, 17800, 1035},
		{2026, 30000, 4217}, {2026, 50000, 10548}, {2026, 69878, 18213}, {2026, 69879, 18213}, {2026, 100000, 30864},
		{2026, 277825, 105550}, {2026, 277826, 105551}, {2026, 500000, 205529},
		// später: jüngster hinterlegter Tarif; früher: ältester
		{2027, 30000, 4217}, {2024, 30000, 4303},
		{2026, -5, 0},
	}
	for _, c := range cases {
		if got := IncomeTax(c.year, c.zvE, false); got != c.want {
			t.Errorf("%d, %d €: %d, erwartet %d", c.year, c.zvE, got, c.want)
		}
	}
	// Splitting: doppelte Steuer auf die Hälfte (ungerades zvE: Hälfte abgerundet)
	if got := IncomeTax(2026, 60000, true); got != 8434 {
		t.Errorf("Splitting: %d", got)
	}
	if got := IncomeTax(2026, 60001, true); got != 8434 {
		t.Errorf("Splitting ungerade: %d", got)
	}
	if TariffYear(2027) != 2026 || TariffYear(2026) != 2026 || TariffYear(2025) != 2025 {
		t.Error("Tarifjahr")
	}
}

func TestSoli(t *testing.T) {
	cases := []struct {
		year      int
		est       int64
		joint     bool
		wantCents int64
	}{
		{2026, 20350, false, 0},      // genau Freigrenze
		{2026, 20351, false, 11},     // 1 € × 11,9 % = 0,119 € → 11 Cent
		{2026, 21000, false, 7735},   // Milderungszone: 650 × 11,9 %
		{2026, 40000, false, 220000}, // voll: 5,5 %
		{2026, 40000, true, 0},       // Freigrenze verdoppelt (40.700)
		{2026, 41000, true, 3570},    // 300 × 11,9 %
		{2025, 20350, false, 4760},   // 2025: Freigrenze 19.950 → 400 × 11,9 %
		{2025, 19950, false, 0},
	}
	for _, c := range cases {
		if got := Soli(c.year, c.est, c.joint); got != c.wantCents {
			t.Errorf("%d %d € joint=%v: %d Cent, erwartet %d", c.year, c.est, c.joint, got, c.wantCents)
		}
	}
}

func TestEstimate(t *testing.T) {
	// 2026, Stichtag 31.03. (Tag 90 von 365): 10.000 € Gewinn → hochgerechnet 40.555,56 €;
	// Abzüge 4.000 € → zvE 36.555 € → ESt 6.139 € (2026, Zone 3).
	r := Estimate(Input{Year: 2026, ProfitCents: 1_000_000, Day: 90, Days: 365, Deductions: 400_000, ChurchBP: 900, Prepaid: 100_000})
	want := Result{TariffYear: 2026, Projected: 4_055_556, ProjectedYet: true, ZvE: 3_655_500, IncomeTax: 613_900, Soli: 0,
		Church: 55_251, Total: 669_151, AvgBP: 1831, DueSoFar: 164_996, Reserve: 64_996, Balance: 569_151}
	if r != want {
		t.Errorf("\n got %+v\nwant %+v", r, want)
	}
	// zu früh im Jahr: keine Hochrechnung
	if r := Estimate(Input{Year: 2026, ProfitCents: 300_000, Day: 10, Days: 365}); r.ProjectedYet || r.Projected != 300_000 {
		t.Errorf("früh: %+v", r)
	}
	// abgeschlossenes Jahr, Verlust: keine Steuer, Vorauszahlungen werden erstattet
	r = Estimate(Input{Year: 2025, ProfitCents: -500_000, Day: 365, Days: 365, Prepaid: 50_000})
	if r.Total != 0 || r.ZvE != 0 || r.Reserve != 0 || r.Balance != -50_000 || r.AvgBP != 0 {
		t.Errorf("Verlust: %+v", r)
	}
	// Schaltjahr, ganzes Jahr: kein Hochrechnungsfaktor
	if r := Estimate(Input{Year: 2028, ProfitCents: 123_456, Day: 366, Days: 366}); r.Projected != 123_456 || r.TariffYear != 2026 {
		t.Errorf("Schaltjahr: %+v", r)
	}
}
