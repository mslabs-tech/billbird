package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Lieferanten: Kontakte für Ausgabenbelege. Ein Beleg behält den Namen, wie er auf ihm steht (receipts.supplier);
// SaveReceipt verknüpft ihn über den Namen (ohne Groß/klein, auch über Aliase) mit dem Lieferanten oder legt einen
// neuen an. Einnahmebelege (Zahler) haben keinen Lieferanten.

type Supplier struct {
	ID       int64
	Number   string
	Name     string
	Contact  string
	Street   string
	Zip      string
	City     string
	Country  string
	Email    string
	Phone    string
	VatID    string
	IBAN     string
	Notes    string
	Archived bool
	// berechnet
	ReceiptCount int
	GrossCents   int64 // Summe der Ausgabenbelege (brutto)
	LastDate     string
	Aliases      []string
}

const supplierCols = `s.id, s.number, s.name, s.contact, s.street, s.zip, s.city, s.country, s.email, s.phone, s.vat_id, s.iban, s.notes, s.archived,
	(SELECT COUNT(*) FROM receipts r WHERE r.supplier_id = s.id),
	(SELECT COALESCE(SUM(r.gross_cents), 0) FROM receipts r WHERE r.supplier_id = s.id),
	(SELECT COALESCE(MAX(r.receipt_date), '') FROM receipts r WHERE r.supplier_id = s.id)`

func scanSupplier(sc scanner) (*Supplier, error) {
	x := &Supplier{}
	err := sc.Scan(&x.ID, &x.Number, &x.Name, &x.Contact, &x.Street, &x.Zip, &x.City, &x.Country, &x.Email, &x.Phone, &x.VatID, &x.IBAN,
		&x.Notes, &x.Archived, &x.ReceiptCount, &x.GrossCents, &x.LastDate)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return x, err
}

func (s *Store) Supplier(id int64) (*Supplier, error) {
	x, err := scanSupplier(s.db.QueryRow("SELECT "+supplierCols+" FROM suppliers s WHERE s.id = ?", id))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT name FROM supplier_aliases WHERE supplier_id = ? ORDER BY name COLLATE NOCASE", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		x.Aliases = append(x.Aliases, a)
	}
	return x, rows.Err()
}

// Suppliers listet Lieferanten nach Name; q sucht in Name, Nummer, Aliasen, E-Mail, Ort, USt-IdNr. und IBAN.
func (s *Store) Suppliers(includeArchived bool, q string, limit int) ([]Supplier, error) {
	where := "WHERE (? OR s.archived = 0)"
	args := []any{includeArchived}
	if q = strings.TrimSpace(q); q != "" {
		cond, a := textMatch(q, "", "s.name", "s.number", "s.contact", "s.email", "s.city", "s.vat_id")
		where += " AND (" + cond + ` OR replace(s.iban, ' ', '') LIKE ? ESCAPE '\'` +
			` OR EXISTS (SELECT 1 FROM supplier_aliases a WHERE a.supplier_id = s.id AND a.name LIKE ? ESCAPE '\')`
		pc, pa := personMatch("supplier", "s.id", q)
		where += " OR " + pc + ")"
		args = append(append(append(args, a...), likeArg(strings.ReplaceAll(q, " ", "")), likeArg(q)), pa...)
	}
	qs := "SELECT " + supplierCols + " FROM suppliers s " + where + " ORDER BY s.archived, s.name COLLATE NOCASE"
	if limit > 0 {
		qs += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.db.Query(qs, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Supplier
	for rows.Next() {
		x, err := scanSupplier(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

// SupplierNames liefert die Namen aktiver Lieferanten (Vorschläge im Belegformular).
func (s *Store) SupplierNames() ([]string, error) {
	rows, err := s.db.Query("SELECT name FROM suppliers WHERE archived = 0 ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (x *Supplier) normalize() error {
	f := func(v *string) { *v = strings.TrimSpace(*v) }
	for _, v := range []*string{&x.Name, &x.Contact, &x.Street, &x.Zip, &x.City, &x.Country, &x.Email, &x.Phone, &x.Notes} {
		f(v)
	}
	x.VatID = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(x.VatID), " ", ""))
	x.IBAN = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(x.IBAN), " ", ""))
	x.Country = strings.ToUpper(x.Country)
	if x.Country == "" {
		x.Country = "DE"
	}
	switch {
	case x.Name == "":
		return invalidf("Name fehlt")
	case len([]rune(x.Name)) > 200:
		return invalidf("Name zu lang (höchstens 200 Zeichen)")
	case len(x.Country) != 2:
		return invalidf("Land bitte als ISO-Code mit zwei Buchstaben (z. B. DE)")
	case x.IBAN != "" && !ValidIBAN(x.IBAN):
		return invalidf("IBAN ungültig (Prüfsumme stimmt nicht)")
	}
	return nil
}

// nameTaken meldet einen anderen Lieferanten mit diesem Namen oder Alias (ohne Groß/klein).
func nameTaken(q querier, name string, self int64) (string, bool) {
	var other string
	err := q.QueryRow(`SELECT number FROM suppliers WHERE name = ? COLLATE NOCASE AND id <> ?
		UNION ALL SELECT s.number FROM supplier_aliases a JOIN suppliers s ON s.id = a.supplier_id WHERE a.name = ? COLLATE NOCASE AND s.id <> ?
		LIMIT 1`, name, self, name, self).Scan(&other)
	return other, err == nil
}

func (s *Store) CreateSupplier(x *Supplier) error {
	if err := x.normalize(); err != nil {
		return err
	}
	return s.withTx(func(tx *sql.Tx) error { return createSupplierTx(tx, x) })
}

func createSupplierTx(tx *sql.Tx, x *Supplier) error {
	if other, ok := nameTaken(tx, x.Name, 0); ok {
		return invalidf("Den Lieferanten „%s“ gibt es schon (%s)", x.Name, other)
	}
	set, err := loadSettings(tx)
	if err != nil {
		return err
	}
	n, err := nextNumber(tx, "supplier")
	if err != nil {
		return err
	}
	x.Number = fmt.Sprintf("%s%05d", set.SupplierPrefix, n)
	res, err := tx.Exec(`INSERT INTO suppliers(number, name, contact, street, zip, city, country, email, phone, vat_id, iban, notes, archived, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		x.Number, x.Name, x.Contact, x.Street, x.Zip, x.City, x.Country, x.Email, x.Phone, x.VatID, x.IBAN, x.Notes, x.Archived, nowTS())
	if err != nil {
		return err
	}
	x.ID, err = res.LastInsertId()
	return err
}

// UpdateSupplier speichert die Stammdaten. Belege behalten den Namen, der auf ihnen steht.
func (s *Store) UpdateSupplier(x *Supplier) error {
	if err := x.normalize(); err != nil {
		return err
	}
	return s.withTx(func(tx *sql.Tx) error {
		if other, ok := nameTaken(tx, x.Name, x.ID); ok {
			return invalidf("Den Namen „%s“ hat schon ein anderer Lieferant (%s) – ggf. zusammenführen", x.Name, other)
		}
		// eigener Alias mit dem neuen Namen wird überflüssig
		if _, err := tx.Exec("DELETE FROM supplier_aliases WHERE supplier_id = ? AND name = ? COLLATE NOCASE", x.ID, x.Name); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE suppliers SET name=?, contact=?, street=?, zip=?, city=?, country=?, email=?, phone=?, vat_id=?, iban=?, notes=?, archived=?
			WHERE id=?`, x.Name, x.Contact, x.Street, x.Zip, x.City, x.Country, x.Email, x.Phone, x.VatID, x.IBAN, x.Notes, x.Archived, x.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// supplierValuesDelete entfernt die Werte eigener Felder eines Lieferanten.
const supplierValuesDelete = `DELETE FROM custom_values WHERE entity_id = ? AND field_id IN (SELECT id FROM custom_fields WHERE entity = 'supplier')`

// DeleteSupplier löscht einen Lieferanten ohne Belege; mit Belegen bitte archivieren.
func (s *Store) DeleteSupplier(id int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM receipts WHERE supplier_id = ?", id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return invalidf("Zu diesem Lieferanten gibt es %d Beleg(e) – bitte archivieren statt löschen", n)
		}
		res, err := tx.Exec("DELETE FROM suppliers WHERE id = ?", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec("DELETE FROM contact_persons WHERE entity = 'supplier' AND entity_id = ?", id); err != nil {
			return err
		}
		_, err = tx.Exec(supplierValuesDelete, id)
		return err
	})
}

// MergeSupplier führt from in into zusammen: Belege und Aliase wandern, der Name von from wird Alias von into
// (künftige Belege mit dieser Schreibweise landen bei into), leere Angaben von into werden aus from ergänzt.
func (s *Store) MergeSupplier(from, into int64) error {
	if from == into {
		return invalidf("Bitte einen anderen Lieferanten wählen")
	}
	return s.withTx(func(tx *sql.Tx) error {
		src, err := scanSupplier(tx.QueryRow("SELECT "+supplierCols+" FROM suppliers s WHERE s.id = ?", from))
		if err != nil {
			return err
		}
		if _, err := scanSupplier(tx.QueryRow("SELECT "+supplierCols+" FROM suppliers s WHERE s.id = ?", into)); err != nil {
			return err
		}
		stmts := []struct {
			q    string
			args []any
		}{
			{"UPDATE receipts SET supplier_id = ? WHERE supplier_id = ?", []any{into, from}},
			{"UPDATE supplier_aliases SET supplier_id = ? WHERE supplier_id = ?", []any{into, from}},
			{"UPDATE contact_persons SET entity_id = ? WHERE entity = 'supplier' AND entity_id = ?", []any{into, from}},
			{`UPDATE suppliers SET
				contact = CASE WHEN contact = '' THEN ? ELSE contact END, street = CASE WHEN street = '' THEN ? ELSE street END,
				zip = CASE WHEN zip = '' THEN ? ELSE zip END, city = CASE WHEN city = '' THEN ? ELSE city END,
				email = CASE WHEN email = '' THEN ? ELSE email END, phone = CASE WHEN phone = '' THEN ? ELSE phone END,
				vat_id = CASE WHEN vat_id = '' THEN ? ELSE vat_id END, iban = CASE WHEN iban = '' THEN ? ELSE iban END,
				notes = CASE WHEN notes = '' THEN ? WHEN ? = '' THEN notes ELSE notes || char(10) || ? END
				WHERE id = ?`, []any{src.Contact, src.Street, src.Zip, src.City, src.Email, src.Phone, src.VatID, src.IBAN,
				src.Notes, src.Notes, src.Notes, into}},
			// eigene Felder: Werte von from ergänzen, wo into keinen hat
			{`INSERT OR IGNORE INTO custom_values(field_id, entity_id, value)
				SELECT v.field_id, ?, v.value FROM custom_values v JOIN custom_fields f ON f.id = v.field_id AND f.entity = 'supplier'
				WHERE v.entity_id = ?`, []any{into, from}},
			{supplierValuesDelete, []any{from}},
			{"DELETE FROM suppliers WHERE id = ?", []any{from}},
			{"INSERT OR REPLACE INTO supplier_aliases(name, supplier_id) VALUES(?, ?)", []any{src.Name, into}},
			// ein Alias mit dem Namen des Ziels selbst ist überflüssig
			{"DELETE FROM supplier_aliases WHERE supplier_id = ? AND name = (SELECT name FROM suppliers WHERE id = ?) COLLATE NOCASE", []any{into, into}},
		}
		for _, st := range stmts {
			if _, err := tx.Exec(st.q, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteSupplierAlias entfernt eine Schreibweise; künftige Belege mit ihr bekommen wieder einen eigenen Lieferanten.
func (s *Store) DeleteSupplierAlias(supplierID int64, name string) error {
	_, err := s.db.Exec("DELETE FROM supplier_aliases WHERE supplier_id = ? AND name = ? COLLATE NOCASE", supplierID, name)
	return err
}

// linkSupplierTx verknüpft einen Ausgabenbeleg mit seinem Lieferanten (über Name oder Alias) oder legt ihn an.
// Leere USt-IdNr. und IBAN des Lieferanten werden aus dem Beleg ergänzt.
func linkSupplierTx(tx *sql.Tx, r *Receipt) error {
	name := strings.TrimSpace(r.Supplier)
	if r.Kind != "expense" || name == "" {
		r.SupplierID = 0
		return nil
	}
	var id int64
	err := tx.QueryRow(`SELECT id FROM suppliers WHERE name = ? COLLATE NOCASE
		UNION ALL SELECT supplier_id FROM supplier_aliases WHERE name = ? COLLATE NOCASE LIMIT 1`, name, name).Scan(&id)
	switch {
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		x := &Supplier{Name: name, VatID: r.SupplierVatID, IBAN: r.SupplierIBAN}
		if x.normalize() != nil {
			x.IBAN = "" // ungültige IBAN aus Fremddaten nicht übernehmen
			if err := x.normalize(); err != nil {
				return err
			}
		}
		if err := createSupplierTx(tx, x); err != nil {
			return err
		}
		r.SupplierID, r.SupplierCreated = x.ID, true
		return nil
	default:
		return err
	}
	r.SupplierID = id
	vat := strings.ToUpper(strings.ReplaceAll(r.SupplierVatID, " ", ""))
	iban := strings.ToUpper(strings.ReplaceAll(r.SupplierIBAN, " ", ""))
	if iban != "" && !ValidIBAN(iban) {
		iban = ""
	}
	_, err = tx.Exec(`UPDATE suppliers SET vat_id = CASE WHEN vat_id = '' THEN ? ELSE vat_id END,
		iban = CASE WHEN iban = '' THEN ? ELSE iban END WHERE id = ?`, vat, iban, id)
	return err
}

// ValidIBAN prüft die Prüfziffer nach ISO 13616 (Modulo 97).
func ValidIBAN(iban string) bool {
	if len(iban) < 15 || len(iban) > 34 {
		return false
	}
	rearr := iban[4:] + iban[:4]
	rem := 0
	for _, c := range rearr {
		switch {
		case c >= '0' && c <= '9':
			rem = (rem*10 + int(c-'0')) % 97
		case c >= 'A' && c <= 'Z':
			rem = (rem*100 + int(c-'A'+10)) % 97
		default:
			return false
		}
	}
	return rem == 1
}
