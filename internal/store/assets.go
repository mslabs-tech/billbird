package store

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"billbird/internal/money"
)

// Anlagegüter und Abschreibung (AfA). Ein Beleg in einer Kategorie der Position
// „anlage“ ist ein Anlagegut: Seine Anschaffungskosten sind keine sofortige
// Betriebsausgabe, sondern werden verteilt (§ 4 Abs. 3 Satz 3, § 7 EStG). Die AfA
// hängt nicht vom Zahlungsdatum ab, sondern von der Anschaffung (Lieferung).
//
// Methoden:
//   - linear (§ 7 Abs. 1 EStG): gleiche Jahresbeträge über die Nutzungsdauer; im
//     Anschaffungsjahr nur die Monate ab dem Anschaffungsmonat (§ 7 Abs. 1 Satz 4).
//     Gerechnet wird monatsgenau über die ganze Laufzeit: Bis Ende eines Jahres sind
//     round(Kosten × Monate / Gesamtmonate) abgeschrieben, die Jahres-AfA ist die
//     Differenz. So ergeben alle Jahre zusammen exakt die Anschaffungskosten.
//   - Sammelposten (§ 6 Abs. 2a EStG) für Güter über 250 € bis 1.000 € netto: im
//     Anschaffungsjahr und den vier Folgejahren je ein Fünftel, unabhängig vom Monat;
//     ein Abgang mindert den Sammelposten nicht.
//
// Bei Abgang (Verkauf, Entnahme, Verschrottung) wird linear bis einschließlich des
// Abgangsmonats abgeschrieben; der Restbuchwert ist im Abgangsjahr Betriebsausgabe.
// Ein Verkaufserlös ist eine Betriebseinnahme und wird als Einnahme erfasst.

const (
	AssetLinear = "linear"
	AssetPool   = "pool"

	MaxAssetLifeYears = 50
	PoolMinCents      = 25001  // Sammelposten: Kosten über 250 €
	PoolMaxCents      = 100000 // … bis 1.000 €
	GWGMaxCents       = 80000  // Sofortabzug bis 800 € (§ 6 Abs. 2 EStG)
)

// AssetYear ist eine Zeile im Anlageverzeichnis für ein Jahr.
type AssetYear struct {
	Year     int
	Opening  int64 // Buchwert am 1.1. (im Anschaffungsjahr 0)
	Addition int64 // Zugang (Anschaffungskosten) im Anschaffungsjahr
	AfA      int64
	Disposal int64 // Restbuchwert bei Abgang
	Closing  int64 // Buchwert am 31.12.
}

// Asset ist ein Anlagegut mit seinem Abschreibungsplan.
type Asset struct {
	Receipt
	Basis    int64  // Anschaffungskosten (netto; bei Kleinunternehmern brutto)
	Acquired string // Anschaffungsdatum (Lieferung), Standard: Belegdatum
	Problem  string // warum (noch) keine AfA gerechnet werden kann
}

// AssetBasis: Anschaffungskosten sind die Kosten ohne abziehbare Vorsteuer.
func AssetBasis(r *Receipt, smallBusiness bool) int64 {
	if smallBusiness {
		return r.GrossCents
	}
	return r.NetCents
}

// AcquisitionDate ist der Tag der Anschaffung (Lieferung), ohne eigene Angabe das Belegdatum.
func (r *Receipt) AcquisitionDate() string { return r.acquired() }

func (r *Receipt) acquired() string {
	if r.AcquiredOn != "" {
		return r.AcquiredOn
	}
	return r.Date
}

// validateAsset prüft die Angaben zur Abschreibung eines Anlageguts.
func (r *Receipt) validateAsset(isAsset bool) error {
	if !isAsset {
		r.AssetMethod, r.AssetLifeYears, r.AcquiredOn, r.DisposedOn = "", 0, "", ""
		return nil
	}
	switch r.AssetMethod {
	case "":
		r.AssetMethod = AssetLinear
	case AssetLinear, AssetPool:
	default:
		return invalidf("Abschreibungsart ungültig")
	}
	if r.AssetMethod == AssetPool {
		r.AssetLifeYears = 5
	}
	if r.AssetLifeYears < 0 || r.AssetLifeYears > MaxAssetLifeYears {
		return invalidf("Nutzungsdauer muss zwischen 1 und %d Jahren liegen", MaxAssetLifeYears)
	}
	for _, d := range []struct{ name, v string }{{"Anschaffungsdatum", r.AcquiredOn}, {"Abgangsdatum", r.DisposedOn}} {
		if d.v != "" {
			if _, err := time.Parse("2006-01-02", d.v); err != nil {
				return invalidf("%s ungültig: %s", d.name, d.v)
			}
		}
	}
	if r.DisposedOn != "" && r.DisposedOn < r.acquired() {
		return invalidf("das Abgangsdatum liegt vor der Anschaffung")
	}
	if r.GrossCents < 0 {
		return invalidf("ein Anlagegut kann keinen negativen Betrag haben")
	}
	return nil
}

// Schedule liefert den Abschreibungsplan vom Anschaffungsjahr bis zum letzten Jahr
// mit Buchwert bzw. bis zum Abgang. Ohne Nutzungsdauer gibt es keinen Plan.
func (a *Asset) Schedule() []AssetYear {
	if a.Problem != "" {
		return nil
	}
	acq, _ := time.Parse("2006-01-02", a.Acquired)
	startYear, startMonth := acq.Year(), int(acq.Month())
	disposalYear, disposalMonth := 0, 0
	if a.DisposedOn != "" {
		d, _ := time.Parse("2006-01-02", a.DisposedOn)
		disposalYear, disposalMonth = d.Year(), int(d.Month())
	}
	var out []AssetYear
	var book, before int64 // Buchwert am Jahresanfang, bis dahin abgeschrieben
	for y := startYear; ; y++ {
		row := AssetYear{Year: y, Opening: book}
		if y == startYear {
			row.Addition = a.Basis
		}
		var done int64 // bis Ende dieses Jahres bzw. bis zum Abgang abgeschrieben
		switch a.AssetMethod {
		case AssetPool:
			k := int64(y - startYear + 1)
			if k > 5 {
				k = 5
			}
			done = money.RoundDiv(a.Basis*k, 5)
		default:
			total := int64(a.AssetLifeYears * 12)
			months := int64((y-startYear)*12 + 12 - startMonth + 1)
			if y == disposalYear {
				months = int64((y-startYear)*12 + disposalMonth - startMonth + 1)
			}
			if months > total {
				months = total
			}
			done = money.RoundDiv(a.Basis*months, total)
		}
		row.AfA = done - before
		before = done
		book = a.Basis - done
		if y == disposalYear && a.AssetMethod != AssetPool {
			row.Disposal = book
			book = 0
		}
		row.Closing = book
		out = append(out, row)
		if book == 0 || (disposalYear != 0 && y >= disposalYear && a.AssetMethod != AssetPool) {
			break
		}
	}
	return out
}

// InYear liefert die Zeile eines Jahres (ok = false, wenn das Gut in dem Jahr nicht geführt wird).
func (a *Asset) InYear(year int) (AssetYear, bool) {
	for _, r := range a.Schedule() {
		if r.Year == year {
			return r, true
		}
	}
	return AssetYear{}, false
}

// NewAsset bereitet einen Beleg der Position „anlage“ für die Abschreibung vor.
func NewAsset(r Receipt, smallBusiness bool) Asset {
	a := Asset{Receipt: r, Basis: AssetBasis(&r, smallBusiness), Acquired: r.acquired()}
	switch {
	case a.AssetMethod == AssetPool && (a.Basis < PoolMinCents || a.Basis > PoolMaxCents):
		a.Problem = "Sammelposten nur für Anschaffungskosten über 250 € bis 1.000 €"
	case a.AssetMethod != AssetPool && a.AssetLifeYears <= 0:
		a.Problem = "Nutzungsdauer fehlt"
	}
	return a
}

// Assets liefert alle Anlagegüter (Belege in Kategorien der Position „anlage“). Die Anschaffungskosten richten
// sich nach dem Kleinunternehmer-Status am Tag der Anschaffung (ohne Vorsteuerabzug brutto).
func (s *Store) Assets() ([]Asset, error) {
	tl, err := s.SmallBusinessTimeline()
	if err != nil {
		return nil, err
	}
	cats, err := s.CategoryMap()
	if err != nil {
		return nil, err
	}
	rs, err := s.Receipts(ReceiptFilter{Kind: "expense", Limit: -1})
	if err != nil {
		return nil, err
	}
	var out []Asset
	for _, r := range rs {
		c, ok := cats[r.Category]
		if !ok || !c.Asset {
			continue
		}
		out = append(out, NewAsset(r, tl.At(r.acquired())))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Acquired != out[j].Acquired {
			return out[i].Acquired < out[j].Acquired
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// AssetRegister ist das Anlageverzeichnis eines Jahres (§ 4 Abs. 3 Satz 5 EStG).
type AssetRegister struct {
	Year    string
	Rows    []AssetRegisterRow
	Total   AssetYear
	Missing []Asset  // Anlagegüter ohne verwendbare Angaben
	Notes   []string // Hinweise zur Prüfung (z. B. uneinheitlicher Sammelposten)
}

type AssetRegisterRow struct {
	Asset
	AssetYear
}

// AssetRegister erstellt das Verzeichnis für ein Jahr: alle Güter, die in dem
// Jahr angeschafft wurden, noch einen Buchwert hatten oder ausgeschieden sind.
func (s *Store) AssetRegister(year string) (*AssetRegister, error) {
	y, err := strconv.Atoi(year)
	if err != nil {
		return nil, invalidf("Jahr ungültig")
	}
	tl, err := s.SmallBusinessTimeline()
	if err != nil {
		return nil, err
	}
	assets, err := s.Assets()
	if err != nil {
		return nil, err
	}
	reg := &AssetRegister{Year: year, Total: AssetYear{Year: y}}
	for _, a := range assets {
		if a.Problem != "" {
			if a.Acquired[:4] <= year {
				reg.Missing = append(reg.Missing, a)
			}
			continue
		}
		row, ok := a.InYear(y)
		if !ok {
			continue
		}
		reg.Rows = append(reg.Rows, AssetRegisterRow{Asset: a, AssetYear: row})
		reg.Total.Opening += row.Opening
		reg.Total.Addition += row.Addition
		reg.Total.AfA += row.AfA
		reg.Total.Disposal += row.Disposal
		reg.Total.Closing += row.Closing
	}
	reg.Notes = s.assetNotes(year, assets, tl)
	n, err := s.smallBusinessMismatch(year, tl)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		reg.Notes = append(reg.Notes, fmt.Sprintf("%d Rechnung(en) aus %s passen nicht zu den eingetragenen Kleinunternehmer-Zeiträumen. Die Anschaffungskosten richten sich nach dem Status am Tag der Anschaffung (Kleinunternehmer brutto, sonst netto) – bitte den Wechsel in den Einstellungen nachtragen.", n, year))
	}
	return reg, nil
}

// assetNotes prüft das Wahlrecht für geringwertige Wirtschaftsgüter: Der
// Sammelposten gilt für alle Güter eines Jahres über 250 € bis 1.000 € einheitlich
// (§ 6 Abs. 2a Satz 5 EStG); wer ihn nutzt, darf nur bis 250 € sofort abziehen.
func (s *Store) assetNotes(year string, assets []Asset, tl SmallBusinessTimeline) []string {
	var notes []string
	pool, linearInRange := 0, 0
	for _, a := range assets {
		if a.Acquired[:4] != year {
			continue
		}
		if a.AssetMethod == AssetPool {
			pool++
		} else if a.Basis >= PoolMinCents && a.Basis <= PoolMaxCents {
			linearInRange++
		}
	}
	if pool > 0 && linearInRange > 0 {
		notes = append(notes, fmt.Sprintf("Sammelposten in %s: %d Anlagegut/-güter über 250 € bis 1.000 € werden linear abgeschrieben. Der Sammelposten gilt einheitlich für alle Güter dieser Größe eines Jahres (§ 6 Abs. 2a EStG).", year, linearInRange))
	}
	cats, err := s.CategoryMap()
	if err != nil {
		return notes
	}
	rs, err := s.Receipts(ReceiptFilter{Kind: "expense", Year: year, Limit: -1})
	if err != nil {
		return notes
	}
	gwgOver, gwgPool := 0, 0
	for _, r := range rs {
		c, ok := cats[r.Category]
		if !ok || c.PosKey != "gwg" {
			continue
		}
		b := AssetBasis(&r, tl.At(r.Date))
		if b > GWGMaxCents {
			gwgOver++
		} else if pool > 0 && b >= PoolMinCents {
			gwgPool++
		}
	}
	if gwgOver > 0 {
		notes = append(notes, fmt.Sprintf("%d Beleg(e) als geringwertiges Wirtschaftsgut über 800 € netto gebucht – das ist nur bis 800 € möglich, darüber bitte als Anlagegut erfassen.", gwgOver))
	}
	if gwgPool > 0 {
		notes = append(notes, fmt.Sprintf("%d geringwertige(s) Wirtschaftsgut/-güter über 250 € sofort abgezogen, obwohl %s ein Sammelposten gebildet wird – dann gehören sie in den Sammelposten.", gwgPool, year))
	}
	return notes
}
