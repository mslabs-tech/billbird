package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// TaxProfile sind die eigenen Angaben für die Steuerschätzung eines Jahres. Alles optional;
// ohne Angaben wird nur der Gewinn als zu versteuerndes Einkommen angesetzt.
type TaxProfile struct {
	Year        int   `json:"-"`
	Joint       bool  `json:"joint"`        // Zusammenveranlagung (Splitting)
	ChurchBP    int64 `json:"church_bp"`    // Kirchensteuer: 0, 800 oder 900 Basispunkte
	OtherIncome int64 `json:"other_income"` // weitere Einkünfte im Jahr (Cent)
	Deductions  int64 `json:"deductions"`   // Abzüge im Jahr (Cent)
	Prepaid     int64 `json:"prepaid"`      // gezahlte Vorauszahlungen im Jahr (Cent)
	Saved       bool  `json:"-"`            // für dieses Jahr gespeichert (sonst Vorgabe)
}

// maxTaxCents begrenzt Eingaben (10 Mio. €) gegen Überläufe und Tippfehler.
const maxTaxCents = 1_000_000_000

func (p *TaxProfile) Validate() error {
	if p.ChurchBP != 0 && p.ChurchBP != 800 && p.ChurchBP != 900 {
		return invalidf("Kirchensteuer: 0, 8 oder 9 %%")
	}
	for _, v := range []struct {
		name  string
		cents int64
	}{{"weitere Einkünfte", p.OtherIncome}, {"Abzüge", p.Deductions}, {"Vorauszahlungen", p.Prepaid}} {
		if v.cents < 0 || v.cents > maxTaxCents {
			return invalidf("%s: Betrag zwischen 0 und 10.000.000 € angeben", v.name)
		}
	}
	if p.Year < 2000 || p.Year > 2100 {
		return invalidf("ungültiges Jahr")
	}
	return nil
}

// TaxProfile liefert die Angaben eines Jahres. Gibt es keine, gelten die des letzten
// früheren Jahres als Vorgabe – ohne Vorauszahlungen, die jedes Jahr neu sind.
func (s *Store) TaxProfile(year int) (TaxProfile, error) {
	var y int
	var data string
	err := s.db.QueryRow("SELECT year, data FROM tax_profiles WHERE year <= ? ORDER BY year DESC LIMIT 1", year).Scan(&y, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return TaxProfile{Year: year}, nil
	}
	if err != nil {
		return TaxProfile{}, err
	}
	var p TaxProfile
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		return TaxProfile{}, err
	}
	p.Year, p.Saved = year, y == year
	if !p.Saved {
		p.Prepaid = 0
	}
	return p, nil
}

func (s *Store) SaveTaxProfile(p TaxProfile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT INTO tax_profiles(year, data) VALUES(?, ?) ON CONFLICT(year) DO UPDATE SET data = excluded.data", p.Year, string(b))
	return err
}
