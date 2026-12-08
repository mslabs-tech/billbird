// Package tax schätzt Einkommensteuer, Solidaritätszuschlag und Kirchensteuer auf den
// Gewinn – als Orientierung für eine Rücklage, nicht als Steuerberechnung oder -beratung.
//
// Gerechnet wird ausschließlich mit Ganzzahlen: zu versteuerndes Einkommen und
// Einkommensteuer in vollen Euro (§ 32a Abs. 1 EStG: beide abgerundet), Zuschläge in Cent.
package tax

import "billbird/internal/money"

// tariff ist der Einkommensteuertarif nach § 32a Abs. 1 EStG für ein Jahr. Beträge in Euro,
// Faktoren und Abzüge in Cent (932,30 → 93230), damit die Formeln exakt bleiben.
type tariff struct {
	year   int
	gfb    int64 // Grundfreibetrag: bis hier 0
	z2End  int64 // Ende Zone 2: (a2·y + 1.400)·y, y = (x − gfb)/10.000
	a2     int64
	z3End  int64 // Ende Zone 3: (a3·z + 2.397)·z + c3, z = (x − z2End)/10.000
	a3, c3 int64
	z4End  int64 // Ende Zone 4: 0,42·x − c4; danach 0,45·x − c5
	c4, c5 int64
	soliFG int64 // Freigrenze Solidaritätszuschlag (Einzelveranlagung), Einkommensteuer in Euro (§ 3 Abs. 3 SolZG)
}

// Stand: geltendes Recht, geprüft am 07.12.2026.
//   - 2025: § 32a EStG i. d. F. des Steuerfortentwicklungsgesetzes (BGBl. 2024 I Nr. 449); Soli-Freigrenze 19.950 €
//   - 2026: § 32a EStG ab VZ 2026 (gesetze-im-internet.de); Soli-Freigrenze 20.350 €
//
// Ein späteres Jahr wird erst eingetragen, wenn der Tarif verkündet ist (für 2027 lag am
// Stichtag nur ein Regierungsentwurf vor). Bis dahin gilt der jüngste Tarif (siehe For).
var tariffs = []tariff{
	{year: 2025, gfb: 12096, z2End: 17443, a2: 93230, z3End: 68480, a3: 17664, c3: 101513, z4End: 277825, c4: 1091192, c5: 1924667, soliFG: 19950},
	{year: 2026, gfb: 12348, z2End: 17799, a2: 91451, z3End: 69878, a3: 17310, c3: 103487, z4End: 277825, c4: 1113563, c5: 1947038, soliFG: 20350},
}

// TariffYear liefert das Jahr des Tarifs, mit dem für year gerechnet wird: das Jahr selbst,
// sonst das nächstliegende hinterlegte (für spätere Jahre der jüngste Tarif).
func TariffYear(year int) int { return tariffFor(year).year }

func tariffFor(year int) tariff {
	t := tariffs[0]
	for _, x := range tariffs {
		if x.year <= year {
			t = x
		}
	}
	return t
}

// est ist die tarifliche Einkommensteuer in Euro für x Euro zu versteuerndes Einkommen.
func (t tariff) est(x int64) int64 {
	const e10 = 10_000_000_000
	switch {
	case x <= t.gfb:
		return 0
	case x <= t.z2End:
		d := x - t.gfb
		return (t.a2*d + 1400*1_000_000) * d / e10
	case x <= t.z3End:
		d := x - t.z2End
		return ((t.a3*d+2397*1_000_000)*d + t.c3*100_000_000) / e10
	case x <= t.z4End:
		return (42*x - t.c4) / 100 // 0,42·x Euro = 42·x Cent; minus c4 Cent; abgerundet auf Euro
	default:
		return (45*x - t.c5) / 100
	}
}

// IncomeTax liefert die Einkommensteuer in Euro für zvE Euro; joint = Splittingverfahren
// (§ 32a Abs. 5 EStG: das Doppelte der Steuer auf die Hälfte).
func IncomeTax(year int, zvE int64, joint bool) int64 {
	if zvE <= 0 {
		return 0
	}
	t := tariffFor(year)
	if joint {
		return 2 * t.est(zvE/2)
	}
	return t.est(zvE)
}

// Soli liefert den Solidaritätszuschlag in Cent zur Einkommensteuer estEuro: 5,5 %, aber erst
// über der Freigrenze und dort höchstens 11,9 % des Unterschieds (Milderungszone, § 4 SolZG);
// Bruchteile eines Cents entfallen.
func Soli(year int, estEuro int64, joint bool) int64 {
	fg := tariffFor(year).soliFG
	if joint {
		fg *= 2
	}
	if estEuro <= fg {
		return 0
	}
	full := estEuro * 100 * 55 / 1000
	mild := (estEuro - fg) * 100 * 119 / 1000
	return min(full, mild)
}

// Input sind die Angaben für die Schätzung eines Jahres.
type Input struct {
	Year        int
	ProfitCents int64 // Gewinn laut EÜR bis zum Stichtag
	Day, Days   int   // Tag im Jahr und Tage des Jahres (Day = Days bei abgeschlossenem Jahr)
	OtherIncome int64 // weitere Einkünfte im Jahr (Cent), z. B. Gehalt, Vermietung
	Deductions  int64 // Abzüge im Jahr (Cent), z. B. Kranken-/Pflegeversicherung, Altersvorsorge
	Joint       bool  // Zusammenveranlagung (Splitting)
	ChurchBP    int64 // Kirchensteuersatz in Basispunkten (0, 800 oder 900)
	Prepaid     int64 // im Jahr schon gezahlte Vorauszahlungen (Cent)
}

// Result ist die Schätzung. Alle Beträge in Cent.
type Result struct {
	TariffYear   int   // Jahr des verwendeten Tarifs
	Projected    int64 // Gewinn hochgerechnet aufs Jahr
	ProjectedYet bool  // false: zu früh im Jahr für eine Hochrechnung (Gewinn bisher)
	ZvE          int64 // geschätztes zu versteuerndes Einkommen (volle Euro, in Cent)
	IncomeTax    int64
	Soli         int64
	Church       int64
	Total        int64
	AvgBP        int64 // Durchschnittssatz auf das zvE in Basispunkten
	DueSoFar     int64 // davon rechnerisch auf die Zeit bis zum Stichtag entfallend
	Reserve      int64 // empfohlene Rücklage heute: DueSoFar − Vorauszahlungen (mindestens 0)
	Balance      int64 // voraussichtliche Nachzahlung (+) bzw. Erstattung (−) fürs Jahr: Total − Vorauszahlungen
}

// projectFromDay: vorher ist eine Hochrechnung nicht aussagekräftig (wie bei der Kleinunternehmergrenze).
const projectFromDay = 14

// Estimate schätzt die Steuer fürs ganze Jahr aus dem bisherigen Gewinn.
func Estimate(in Input) Result {
	r := Result{TariffYear: TariffYear(in.Year), Projected: in.ProfitCents}
	if in.Days <= 0 || in.Day <= 0 || in.Day > in.Days {
		in.Day, in.Days = 1, 1
	}
	if in.Day >= projectFromDay || in.Day == in.Days {
		r.ProjectedYet = true
		r.Projected = money.RoundDiv(in.ProfitCents*int64(in.Days), int64(in.Day))
	}
	zvE := r.Projected + in.OtherIncome - in.Deductions
	if zvE < 0 {
		zvE = 0
	}
	zvEEuro := zvE / 100 // abrunden auf volle Euro
	r.ZvE = zvEEuro * 100
	est := IncomeTax(in.Year, zvEEuro, in.Joint)
	r.IncomeTax = est * 100
	r.Soli = Soli(in.Year, est, in.Joint)
	r.Church = r.IncomeTax * in.ChurchBP / 10000
	r.Total = r.IncomeTax + r.Soli + r.Church
	if r.ZvE > 0 {
		r.AvgBP = money.RoundDiv(r.Total*10000, r.ZvE)
	}
	r.DueSoFar = money.RoundDiv(r.Total*int64(in.Day), int64(in.Days))
	r.Reserve = max(0, r.DueSoFar-in.Prepaid)
	r.Balance = r.Total - in.Prepaid
	return r
}
