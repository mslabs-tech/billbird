// Package money rechnet mit Ganzzahlen: Beträge in Cent, Mengen in
// Tausendsteln, Steuersätze in Basispunkten (19 % = 1900). Keine Gleitkommazahlen.
package money

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

var ErrInvalid = errors.New("ungültige Zahl")

// ErrAmbiguous: „1.234“ kann 1234 oder 1,234 heißen – lieber nachfragen als raten.
// ErrPrecision: mehr Nachkommastellen, als gespeichert werden können. Eingaben
// werden nicht stillschweigend gerundet – sonst stünde ein anderer Betrag auf dem Beleg.
var ErrPrecision = errors.New("zu viele Nachkommastellen")

var ErrAmbiguous = errors.New("mehrdeutige Zahl: bitte mit Komma als Dezimaltrenner schreiben, z. B. 1234 oder 1,234")

// RoundDiv teilt a durch b und rundet kaufmännisch (halb weg von null).
func RoundDiv(a, b int64) int64 {
	if b < 0 {
		a, b = -a, -b
	}
	if a >= 0 {
		return (a + b/2) / b
	}
	return -((-a + b/2) / b)
}

// MulDiv berechnet a × b ÷ c kaufmännisch gerundet (halb weg von null), ohne
// Überlauf im Zwischenergebnis. Das Ergebnis muss in int64 passen.
func MulDiv(a, b, c int64) int64 {
	if c == 0 {
		panic("money.MulDiv: Division durch 0")
	}
	p := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(c)
	neg := (p.Sign() < 0) != (d.Sign() < 0)
	p.Abs(p)
	d.Abs(d)
	q, r := new(big.Int).QuoRem(p, d, new(big.Int))
	if r.Lsh(r, 1).Cmp(d) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	return q.Int64()
}

// LineNet berechnet den Nettobetrag einer Position in Cent.
func LineNet(qtyMilli, priceCents int64) int64 { return RoundDiv(qtyMilli*priceCents, 1000) }

// Line ist eine Position: Menge in Tausendsteln, Einzelpreis in Cent, Steuersatz und Rabatt in Basispunkten.
type Line struct{ QtyMilli, PriceCents, RateBP, DiscountBP int64 }

// Discount ist der Rabattbetrag auf a bei bp Basispunkten, kaufmännisch auf Cent gerundet.
func Discount(a, bp int64) int64 { return RoundDiv(a*bp, 10000) }

// Amount ist der Zeilenbetrag nach Positionsrabatt: Menge × Preis gerundet, davon der Rabatt gerundet abgezogen.
func (l Line) Amount() int64 {
	a := LineNet(l.QtyMilli, l.PriceCents)
	return a - Discount(a, l.DiscountBP)
}

// TaxGroup fasst die Positionen eines Steuersatzes zusammen: Lines ist die Summe der Zeilenbeträge (netto),
// Allowance der Anteil des Rabatts auf die Gesamtsumme (netto), Base = Lines − Allowance die Steuerbasis.
type TaxGroup struct{ RateBP, Base, Tax, Lines, Allowance int64 }

func groupIndex(groups *[]TaxGroup, idx map[int64]int, r int64) int {
	i, ok := idx[r]
	if !ok {
		*groups = append(*groups, TaxGroup{RateBP: r})
		i = len(*groups) - 1
		idx[r] = i
	}
	return i
}

// Totals summiert Positionen mit Nettopreisen. Ein Rabatt auf die Gesamtsumme (discountBP) wird je
// Steuersatz von der Summe der Zeilenbeträge abgezogen und kaufmännisch gerundet; die Steuer wird je
// Steuersatz auf die verbleibende Basis gerechnet (so verlangt es auch EN 16931, BR-S-08).
func Totals(lines []Line, smallBusiness bool, discountBP int64) (net, tax int64, groups []TaxGroup) {
	idx := map[int64]int{}
	for _, l := range lines {
		r := l.RateBP
		if smallBusiness {
			r = 0
		}
		groups[groupIndex(&groups, idx, r)].Lines += l.Amount()
	}
	for i := range groups {
		g := &groups[i]
		g.Allowance = Discount(g.Lines, discountBP)
		g.Base = g.Lines - g.Allowance
		g.Tax = RoundDiv(g.Base*g.RateBP, 10000)
		net += g.Base
		tax += g.Tax
	}
	sort.Slice(groups, func(a, b int) bool { return groups[a].RateBP > groups[b].RateBP })
	return net, tax, groups
}

// TotalsGross summiert Positionen mit Bruttopreisen (Preise inkl. Umsatzsteuer).
// Je Steuersatz wird der Rabatt auf die Gesamtsumme von der Bruttosumme abgezogen (gerundet), dann die
// Steuer aus dem Rest herausgerechnet und kaufmännisch gerundet; Netto = Brutto − Steuer. Die Bruttosumme
// bleibt damit centgenau so, wie sie bezahlt wird. Lines ist das Netto der Positionen vor dem Gesamtrabatt,
// Allowance = Lines − Base der Rabatt netto. lineNets verteilt Lines so auf die Positionen, dass deren
// Summe genau stimmt (EN 16931 BR-CO-10, BR-S-08); die Steuer weicht von Basis × Satz höchstens um einen
// Cent ab.
func TotalsGross(lines []Line, smallBusiness bool, discountBP int64) (net, tax int64, groups []TaxGroup, lineNets []int64) {
	idx := map[int64]int{}
	gross := map[int64]int64{}
	lineNets = make([]int64, len(lines))
	rate := func(l Line) int64 {
		if smallBusiness {
			return 0
		}
		return l.RateBP
	}
	for k, l := range lines {
		r := rate(l)
		g := l.Amount() // Zeilenbetrag brutto
		lineNets[k] = RoundDiv(g*10000, 10000+r)
		groupIndex(&groups, idx, r)
		gross[r] += g
	}
	for i := range groups {
		gr := &groups[i]
		r, g := gr.RateBP, gross[gr.RateBP]
		gr.Lines = g - RoundDiv(g*r, 10000+r)
		g -= Discount(g, discountBP)
		gr.Tax = RoundDiv(g*r, 10000+r)
		gr.Base = g - gr.Tax
		gr.Allowance = gr.Lines - gr.Base
		net += gr.Base
		tax += gr.Tax
		// Rundungsrest auf die betragsmäßig größte Position der Gruppe
		sum, big := int64(0), -1
		for k, l := range lines {
			if rate(l) != r {
				continue
			}
			sum += lineNets[k]
			if big < 0 || abs(lineNets[k]) > abs(lineNets[big]) {
				big = k
			}
		}
		if big >= 0 {
			lineNets[big] += gr.Lines - sum
		}
	}
	sort.Slice(groups, func(a, b int) bool { return groups[a].RateBP > groups[b].RateBP })
	return net, tax, groups, lineNets
}

// GrossOf liefert den Bruttobetrag zu einem Nettobetrag.
func GrossOf(net, rateBP int64) int64 { return net + RoundDiv(net*rateBP, 10000) }

// NetFromGross rechnet einen Bruttobetrag zurück. exact ist false, wenn sich
// der Bruttobetrag mit Netto + gerundeter Steuer nicht centgenau abbilden lässt.
func NetFromGross(gross, rateBP int64) (net int64, exact bool) {
	net = RoundDiv(gross*10000, 10000+rateBP)
	best, bestDiff := net, abs(GrossOf(net, rateBP)-gross)
	for _, c := range []int64{net - 2, net - 1, net + 1, net + 2} {
		if d := abs(GrossOf(c, rateBP) - gross); d < bestDiff {
			best, bestDiff = c, d
		}
	}
	return best, bestDiff == 0
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func pow10(n int) int64 {
	p := int64(1)
	for i := 0; i < n; i++ {
		p *= 10
	}
	return p
}

// Parse liest Eingaben von Menschen und aus deutschen CSV-Dateien: "1.234,56",
// "1234,56", "1234.56" oder "-12 €", als Ganzzahl mit der angegebenen Anzahl
// Nachkommastellen. Tausenderpunkte müssen korrekt gruppiert sein; "1.234" ohne
// Komma ist mehrdeutig (ErrAmbiguous), "1,234.56" ungültig. Für Maschinenformate
// (XML, JSON) ParseDecimal verwenden.
// Mehr Nachkommastellen als decimals (außer Nullen) ergeben ErrPrecision.
func Parse(s string, decimals int) (int64, error) { return parseHuman(s, decimals, false, true) }

// ParseGerman liest Zahlen in deutscher Schreibweise, bei denen der Punkt immer
// Tausendertrenner ist ("-2.000" = -2000, "1.234,5" = 1234,50). Für Dateien, die
// nachweislich deutsch formatiert sind (z. B. Bank-CSV mit Komma als Dezimaltrenner).
// Überzählige Nachkommastellen werden kaufmännisch gerundet.
func ParseGerman(s string, decimals int) (int64, error) { return parseHuman(s, decimals, true, false) }

func parseHuman(s string, decimals int, german, exact bool) (int64, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "EUR")
	s = strings.TrimSuffix(s, "€")
	s = strings.NewReplacer(" ", "", " ", "", "'", "").Replace(s)
	if s == "" {
		return 0, ErrInvalid
	}
	neg := false
	switch s[0] {
	case '-':
		neg, s = true, s[1:]
	case '+':
		s = s[1:]
	}
	if strings.HasSuffix(s, "-") { // manche Banken: "12,00-"
		if neg {
			return 0, ErrInvalid // "-12,00-"
		}
		neg, s = true, strings.TrimSuffix(s, "-")
	}
	switch {
	case strings.Contains(s, ","):
		ip, fp, _ := strings.Cut(s, ",")
		if strings.Contains(fp, ",") || strings.Contains(fp, ".") || (strings.Contains(ip, ".") && !grouped(ip)) {
			return 0, ErrInvalid
		}
		s = strings.ReplaceAll(ip, ".", "") + "." + fp
	case strings.Count(s, ".") > 1 || (german && strings.Contains(s, ".")):
		if !grouped(s) {
			return 0, ErrInvalid
		}
		s = strings.ReplaceAll(s, ".", "")
	case strings.Count(s, ".") == 1:
		ip, fp, _ := strings.Cut(s, ".")
		if len(fp) == 3 && ip != "" && ip[0] != '0' {
			return 0, ErrAmbiguous
		}
	}
	return parsePlain(s, decimals, neg, exact)
}

// ParseDecimal liest maschinenlesbare Zahlen ("1234.56", "-0.5", "100.000"):
// Punkt als Dezimaltrenner, keine Tausendertrennzeichen.
func ParseDecimal(s string, decimals int) (int64, error) { return parseDecimal(s, decimals, false) }

// ParseDecimalExact wie ParseDecimal, aber ohne Rundung: mehr Nachkommastellen
// als decimals (außer Nullen) ergeben ErrPrecision. Für Eingaben über die API.
func ParseDecimalExact(s string, decimals int) (int64, error) { return parseDecimal(s, decimals, true) }

func parseDecimal(s string, decimals int, exact bool) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, ErrInvalid
	}
	neg := false
	switch s[0] {
	case '-':
		neg, s = true, s[1:]
	case '+':
		s = s[1:]
	}
	if strings.Count(s, ".") > 1 {
		return 0, ErrInvalid
	}
	return parsePlain(s, decimals, neg, exact)
}

// grouped prüft Tausendergruppen: "1.234.567" ja, "12.34" nein.
func grouped(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts[0]) < 1 || len(parts[0]) > 3 || !digits(parts[0]) {
		return false
	}
	for _, p := range parts[1:] {
		if len(p) != 3 || !digits(p) {
			return false
		}
	}
	return true
}

func parsePlain(s string, decimals int, neg, exact bool) (int64, error) {
	ip, fp, _ := strings.Cut(s, ".")
	if ip == "" && fp == "" {
		return 0, ErrInvalid // nur Vorzeichen oder Trennzeichen
	}
	ip = strings.TrimLeft(ip, "0")
	if ip == "" {
		ip = "0"
	}
	// höchstens 18 Stellen insgesamt: 10^18 passt sicher in int64, mehr liefe beim Ausrechnen über
	if !digits(ip) || !digits(fp) || len(ip) > 15 || len(ip)+decimals > 18 {
		return 0, ErrInvalid
	}
	roundUp := false
	if exact && len(fp) > decimals && strings.Trim(fp[decimals:], "0") != "" {
		return 0, ErrPrecision
	}
	if len(fp) > decimals {
		roundUp = fp[decimals] >= '5'
		fp = fp[:decimals]
	}
	fp += strings.Repeat("0", decimals-len(fp))
	iv, _ := strconv.ParseInt(ip, 10, 64)
	var fv int64
	if fp != "" {
		fv, _ = strconv.ParseInt(fp, 10, 64)
	}
	v := iv*pow10(decimals) + fv
	if roundUp {
		v++
	}
	if neg {
		v = -v
	}
	return v, nil
}

func digits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Format gibt deutsch formatiert mit Tausenderpunkten aus: 1.234,56
func Format(v int64, decimals int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	p := pow10(decimals)
	s := group(strconv.FormatInt(v/p, 10))
	if decimals > 0 {
		s += "," + fmt.Sprintf("%0*d", decimals, v%p)
	}
	if neg {
		s = "-" + s
	}
	return s
}

// FormatTrim wie Format, aber ohne überflüssige Nullen: 1,5 statt 1,500.
func FormatTrim(v int64, decimals int) string {
	s := Format(v, decimals)
	if strings.Contains(s, ",") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ",")
	}
	return s
}

// Plain gibt maschinenlesbar aus: 1234.56
func Plain(v int64, decimals int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	p := pow10(decimals)
	s := strconv.FormatInt(v/p, 10)
	if decimals > 0 {
		s += "." + fmt.Sprintf("%0*d", decimals, v%p)
	}
	if neg {
		s = "-" + s
	}
	return s
}

// Input formatiert für Eingabefelder: 1234,5
func Input(v int64, decimals int) string {
	s := strings.Replace(Plain(v, decimals), ".", ",", 1)
	if strings.Contains(s, ",") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ",")
	}
	return s
}

func EUR(c int64) string   { return Format(c, 2) + " €" }
func Rate(bp int64) string { return FormatTrim(bp, 2) + " %" }

func group(s string) string {
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
