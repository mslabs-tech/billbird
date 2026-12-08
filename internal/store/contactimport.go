package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// ImportRowError ist ein Fehler in einer Zeile einer Importdatei (Zeile wie in der Datei gezählt).
type ImportRowError struct {
	Line int
	Msg  string
}

func (e ImportRowError) Error() string { return fmt.Sprintf("Zeile %d: %s", e.Line, e.Msg) }

// ImportResult fasst einen Import zusammen.
type ImportResult struct {
	Created int
	Skipped []string // übersprungene Dubletten (Name und Grund)
}

// ImportCustomer ist eine Zeile eines Kundenimports.
type ImportCustomer struct {
	Line     int
	Customer Customer
}

// maxImportErrors begrenzt die gemeldeten Zeilenfehler.
const maxImportErrors = 20

// ImportCustomers legt Kunden an – alle oder keinen: Ist eine Zeile ungültig, wird nichts
// gespeichert und die Fehler werden zurückgegeben. Nummern vergibt Billbird neu (lückenlos);
// Dubletten werden übersprungen: gleiche Billbird-Nummer (erneuter Import eines Exports) oder
// gleicher Name, gleiche PLZ und gleicher Ort (ohne Groß/klein), auch innerhalb der Datei.
func (s *Store) ImportCustomers(rows []ImportCustomer) (ImportResult, []ImportRowError, error) {
	var res ImportResult
	var bad []ImportRowError
	for i := range rows {
		c := &rows[i].Customer
		normalizeCustomer(c)
		err := validateCustomer(c)
		if err == nil {
			err = s.checkTerms(c)
		}
		if err != nil && len(bad) < maxImportErrors {
			bad = append(bad, ImportRowError{rows[i].Line, err.Error()})
		}
	}
	if len(bad) > 0 {
		return res, bad, nil
	}
	err := s.withTx(func(tx *sql.Tx) error {
		seen := map[string]bool{}
		for i := range rows {
			c := &rows[i].Customer
			key := strings.ToLower(c.Name + "\x00" + c.Zip + "\x00" + c.City)
			if c.Number != "" {
				var id int64
				if tx.QueryRow("SELECT id FROM customers WHERE number = ?", c.Number).Scan(&id) == nil {
					res.Skipped = append(res.Skipped, c.Name+" (Nummer "+c.Number+" vorhanden)")
					continue
				}
			}
			var id int64
			if seen[key] || tx.QueryRow(`SELECT id FROM customers WHERE lower(name) = lower(?) AND lower(zip) = lower(?) AND lower(city) = lower(?)`,
				c.Name, c.Zip, c.City).Scan(&id) == nil {
				res.Skipped = append(res.Skipped, c.Name+" (gleicher Name und Ort vorhanden)")
				continue
			}
			seen[key] = true
			if err := createCustomerTx(tx, c); err != nil {
				return err
			}
			res.Created++
		}
		return nil
	})
	return res, nil, err
}

func normalizeCustomer(c *Customer) {
	for _, v := range []*string{&c.Number, &c.Name, &c.Contact, &c.Street, &c.Zip, &c.City, &c.Email, &c.BuyerRef, &c.Notes} {
		*v = strings.TrimSpace(*v)
	}
	c.Country = strings.ToUpper(strings.TrimSpace(c.Country))
	if c.Country == "" {
		c.Country = "DE"
	}
	c.VatID = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(c.VatID), " ", ""))
}

func validateCustomer(c *Customer) error {
	switch {
	case c.Name == "":
		return invalidf("Name fehlt")
	case len([]rune(c.Name)) > 200:
		return invalidf("Name zu lang (höchstens 200 Zeichen)")
	case len(c.Country) != 2:
		return invalidf("Land bitte als ISO-Code mit zwei Buchstaben (z. B. DE)")
	case c.Email != "" && !strings.Contains(c.Email, "@"):
		return invalidf("E-Mail-Adresse „%s“ ungültig", c.Email)
	}
	return nil
}

// ImportSupplier ist eine Zeile eines Lieferantenimports.
type ImportSupplier struct {
	Line     int
	Supplier Supplier
}

// ImportSuppliers legt Lieferanten an – alle oder keinen (wie ImportCustomers). Dubletten: gleiche
// Billbird-Nummer oder gleicher Name bzw. Alias (ohne Groß/klein), auch innerhalb der Datei.
func (s *Store) ImportSuppliers(rows []ImportSupplier) (ImportResult, []ImportRowError, error) {
	var res ImportResult
	var bad []ImportRowError
	for i := range rows {
		x := &rows[i].Supplier
		x.Number = strings.TrimSpace(x.Number)
		err := x.normalize()
		if err == nil && x.Email != "" && !strings.Contains(x.Email, "@") {
			err = invalidf("E-Mail-Adresse „%s“ ungültig", x.Email)
		}
		if err != nil && len(bad) < maxImportErrors {
			bad = append(bad, ImportRowError{rows[i].Line, err.Error()})
		}
	}
	if len(bad) > 0 {
		return res, bad, nil
	}
	err := s.withTx(func(tx *sql.Tx) error {
		for i := range rows {
			x := &rows[i].Supplier
			if x.Number != "" {
				var id int64
				if tx.QueryRow("SELECT id FROM suppliers WHERE number = ?", x.Number).Scan(&id) == nil {
					res.Skipped = append(res.Skipped, x.Name+" (Nummer "+x.Number+" vorhanden)")
					continue
				}
			}
			if _, ok := nameTaken(tx, x.Name, 0); ok {
				res.Skipped = append(res.Skipped, x.Name+" (Name vorhanden)")
				continue
			}
			if err := createSupplierTx(tx, x); err != nil {
				return err
			}
			res.Created++
		}
		return nil
	})
	return res, nil, err
}

// ImportArticle ist eine Zeile eines Artikelimports.
type ImportArticle struct {
	Line    int
	Article Article
}

// ImportArticles legt Artikel an – alle oder keinen (wie ImportCustomers). Dubletten werden übersprungen: gleiche
// Artikelnummer bzw. – ohne Nummer – gleiche Bezeichnung ohne Nummer (ohne Groß/klein), auch innerhalb der Datei.
func (s *Store) ImportArticles(rows []ImportArticle) (ImportResult, []ImportRowError, error) {
	var res ImportResult
	var bad []ImportRowError
	for i := range rows {
		if err := rows[i].Article.validate(); err != nil && len(bad) < maxImportErrors {
			bad = append(bad, ImportRowError{rows[i].Line, strings.TrimSuffix(err.Error(), ".")})
		}
	}
	if len(bad) > 0 {
		return res, bad, nil
	}
	err := s.withTx(func(tx *sql.Tx) error {
		seen := map[string]bool{}
		now := nowTS()
		for i := range rows {
			a := &rows[i].Article
			var id int64
			if a.Number != "" {
				if seen["#"+a.Number] || tx.QueryRow("SELECT id FROM articles WHERE number = ?", a.Number).Scan(&id) == nil {
					res.Skipped = append(res.Skipped, a.Name+" (Nummer "+a.Number+" vorhanden)")
					continue
				}
				seen["#"+a.Number] = true
			} else {
				key := strings.ToLower(a.Name)
				if seen[key] || tx.QueryRow("SELECT id FROM articles WHERE number IS NULL AND lower(name) = lower(?)", a.Name).Scan(&id) == nil {
					res.Skipped = append(res.Skipped, a.Name+" (Bezeichnung vorhanden)")
					continue
				}
				seen[key] = true
			}
			r, err := tx.Exec(`INSERT INTO articles(number, name, description, unit, price_cents, price_gross, tax_rate_bp, archived, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?)`, nullStr(a.Number), a.Name, a.Description, a.Unit, a.PriceCents, a.PriceGross, a.RateBP, a.Archived, now, now)
			if err != nil {
				return err
			}
			a.ID, _ = r.LastInsertId()
			res.Created++
		}
		return nil
	})
	return res, nil, err
}
