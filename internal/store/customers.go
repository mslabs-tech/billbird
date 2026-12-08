package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Customer struct {
	ID          int64
	Number      string
	Name        string
	Contact     string
	Street      string
	Zip         string
	City        string
	Country     string
	Email       string
	VatID       string
	BuyerRef    string // Leitweg-ID / Käuferreferenz für E-Rechnungen
	Notes       string
	ExternalRef string // z. B. Stripe-Kunden-ID
	Archived    bool

	// Zahlungsbedingungen, siehe Terms
	OwnPaymentDays bool // false = Zahlungsziel aus den Einstellungen
	PaymentDays    int
	SkontoMode     string // "" = wie Einstellungen, "none" = kein Skonto, "own" = SkontoBP/SkontoDays
	SkontoBP       int64
	SkontoDays     int

	// DocFields sind die eigenen Felder für Dokumente als JSON (siehe customfields.go)
	DocFields string
}

const customerCols = "id, number, name, contact, street, zip, city, country, email, vat_id, buyer_ref, notes, COALESCE(external_ref,''), archived, payment_days, skonto_bp, skonto_days, " + docFieldsSQL

type scanner interface{ Scan(...any) error }

func scanCustomer(r scanner) (*Customer, error) {
	c := &Customer{}
	var pd, sbp, sd sql.NullInt64
	err := r.Scan(&c.ID, &c.Number, &c.Name, &c.Contact, &c.Street, &c.Zip, &c.City, &c.Country, &c.Email, &c.VatID, &c.BuyerRef, &c.Notes, &c.ExternalRef, &c.Archived,
		&pd, &sbp, &sd, &c.DocFields)
	c.DocFields = normFields(c.DocFields)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	c.OwnPaymentDays, c.PaymentDays = pd.Valid, int(pd.Int64)
	switch {
	case !sbp.Valid:
	case sbp.Int64 == 0:
		c.SkontoMode = "none"
	default:
		c.SkontoMode, c.SkontoBP, c.SkontoDays = "own", sbp.Int64, int(sd.Int64)
	}
	return c, err
}

func (s *Store) Customer(id int64) (*Customer, error) {
	return scanCustomer(s.db.QueryRow("SELECT "+customerCols+" FROM customers WHERE id = ?", id))
}

func (s *Store) CustomerByExternalRef(ref string) (*Customer, error) {
	return scanCustomer(s.db.QueryRow("SELECT "+customerCols+" FROM customers WHERE external_ref = ?", ref))
}

func (s *Store) CustomerByEmail(email string) (*Customer, error) {
	return scanCustomer(s.db.QueryRow("SELECT "+customerCols+" FROM customers WHERE email <> '' AND lower(email) = lower(?) ORDER BY id LIMIT 1", email))
}

func (s *Store) Customers(includeArchived bool, q string) ([]Customer, error) {
	where := "WHERE (? OR archived = 0)"
	args := []any{includeArchived}
	if q = strings.TrimSpace(q); q != "" {
		cond, a := textMatch(q, "", "name", "number", "contact", "email", "city")
		pc, pa := personMatch("customer", "customers.id", q)
		where += " AND (" + cond + " OR " + pc + ")"
		args = append(append(args, a...), pa...)
	}
	rows, err := s.db.Query("SELECT "+customerCols+" FROM customers "+where+" ORDER BY name COLLATE NOCASE", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Customer
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) CreateCustomer(c *Customer) error {
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("Name fehlt")
	}
	if err := s.checkTerms(c); err != nil {
		return err
	}
	if c.Country == "" {
		c.Country = "DE"
	}
	return s.withTx(func(tx *sql.Tx) error { return createCustomerTx(tx, c) })
}

func createCustomerTx(tx *sql.Tx, c *Customer) error {
	st, err := loadSettings(tx)
	if err != nil {
		return err
	}
	n, err := nextNumber(tx, "customer")
	if err != nil {
		return err
	}
	c.Number = fmt.Sprintf("%s%05d", st.CustomerPrefix, n)
	pd, sbp, sd := c.termsSQL()
	res, err := tx.Exec(`INSERT INTO customers(number, name, contact, street, zip, city, country, email, vat_id, buyer_ref, notes, external_ref, archived, created_at,
		payment_days, skonto_bp, skonto_days)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.Number, c.Name, c.Contact, c.Street, c.Zip, c.City, c.Country, c.Email, c.VatID, c.BuyerRef, c.Notes, nullStr(c.ExternalRef), c.Archived, nowTS(),
		pd, sbp, sd)
	if err != nil {
		return err
	}
	c.ID, err = res.LastInsertId()
	return err
}

func (s *Store) UpdateCustomer(c *Customer) error {
	if strings.TrimSpace(c.Name) == "" {
		return errors.New("Name fehlt")
	}
	if err := s.checkTerms(c); err != nil {
		return err
	}
	pd, sbp, sd := c.termsSQL()
	_, err := s.db.Exec(`UPDATE customers SET name=?, contact=?, street=?, zip=?, city=?, country=?, email=?, vat_id=?, buyer_ref=?, notes=?, external_ref=?, archived=?,
		payment_days=?, skonto_bp=?, skonto_days=? WHERE id=?`,
		c.Name, c.Contact, c.Street, c.Zip, c.City, c.Country, c.Email, c.VatID, c.BuyerRef, c.Notes, nullStr(c.ExternalRef), c.Archived,
		pd, sbp, sd, c.ID)
	return err
}
