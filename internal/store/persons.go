package store

import (
	"database/sql"
	"errors"
	"net/mail"
	"strings"
	"unicode/utf8"
)

// Weitere Ansprechpartner an Kunden und Lieferanten (Tabelle contact_persons). Das Feld „Ansprechpartner“ des
// Kontakts bleibt der Hauptansprechpartner (steht bei Rechnungen als „z. Hd.“); hier stehen beliebig viele weitere
// mit Funktion, E-Mail und Telefon.

// MaxPersons ist die Höchstzahl der Ansprechpartner je Kontakt.
const MaxPersons = 50

type Person struct {
	ID       int64
	Entity   string // customer | supplier
	EntityID int64
	Name     string
	Role     string // Funktion, z. B. „Buchhaltung“
	Email    string
	Phone    string
	Notes    string
	CopyDocs bool // beim Versand von Rechnung, Angebot, Mahnung als Kopie (Cc) vorschlagen
}

const personCols = "id, entity, entity_id, name, role, email, phone, notes, copy_docs"

func scanPerson(r scanner) (*Person, error) {
	p := &Person{}
	err := r.Scan(&p.ID, &p.Entity, &p.EntityID, &p.Name, &p.Role, &p.Email, &p.Phone, &p.Notes, &p.CopyDocs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// Persons liefert die Ansprechpartner eines Kontakts (nach Name).
func (s *Store) Persons(entity string, id int64) ([]Person, error) {
	rows, err := s.db.Query("SELECT "+personCols+" FROM contact_persons WHERE entity = ? AND entity_id = ? ORDER BY name COLLATE NOCASE, id", entity, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		p, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) Person(id int64) (*Person, error) {
	return scanPerson(s.db.QueryRow("SELECT "+personCols+" FROM contact_persons WHERE id = ?", id))
}

// CopyEmails sind die E-Mail-Adressen der Ansprechpartner eines Kunden mit „Kopie von Dokumenten“.
func (s *Store) CopyEmails(customerID int64) []string {
	list, _ := s.Persons("customer", customerID)
	var out []string
	for _, p := range list {
		if p.CopyDocs && p.Email != "" {
			out = append(out, p.Email)
		}
	}
	return out
}

// SavePerson legt einen Ansprechpartner an (ID 0) oder ändert ihn. Art und Kontakt bleiben beim Ändern gleich.
func (s *Store) SavePerson(p *Person) error {
	p.Name, p.Role, p.Email, p.Phone, p.Notes = strings.TrimSpace(p.Name), strings.TrimSpace(p.Role), strings.TrimSpace(p.Email),
		strings.TrimSpace(p.Phone), strings.TrimSpace(p.Notes)
	switch {
	case p.Entity != "customer" && p.Entity != "supplier":
		return invalidf("unbekannte Kontaktart")
	case p.Name == "":
		return invalidf("Bitte einen Namen angeben.")
	case utf8.RuneCountInString(p.Name) > 120 || utf8.RuneCountInString(p.Role) > 80:
		return invalidf("Name höchstens 120, Funktion höchstens 80 Zeichen.")
	case utf8.RuneCountInString(p.Phone) > 40 || utf8.RuneCountInString(p.Email) > 200 || utf8.RuneCountInString(p.Notes) > 1000:
		return invalidf("Telefon höchstens 40, E-Mail 200, Notiz 1000 Zeichen.")
	case p.CopyDocs && p.Email == "":
		return invalidf("Für „Kopie von Dokumenten“ braucht der Ansprechpartner eine E-Mail-Adresse.")
	case p.CopyDocs && p.Entity != "customer":
		return invalidf("„Kopie von Dokumenten“ gibt es nur bei Kunden.")
	}
	if p.Email != "" {
		a, err := mail.ParseAddress(p.Email)
		if err != nil || a.Address != p.Email || !strings.Contains(p.Email, "@") {
			return invalidf("E-Mail-Adresse „%s“ ist ungültig.", p.Email)
		}
	}
	return s.withTx(func(tx *sql.Tx) error {
		table := map[string]string{"customer": "customers", "supplier": "suppliers"}[p.Entity]
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE id = ?", p.EntityID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		now := nowTS()
		if p.ID == 0 {
			if err := tx.QueryRow("SELECT COUNT(*) FROM contact_persons WHERE entity = ? AND entity_id = ?", p.Entity, p.EntityID).Scan(&n); err != nil {
				return err
			}
			if n >= MaxPersons {
				return invalidf("Höchstens %d Ansprechpartner je Kontakt.", MaxPersons)
			}
			res, err := tx.Exec(`INSERT INTO contact_persons(entity, entity_id, name, role, email, phone, notes, copy_docs, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?)`, p.Entity, p.EntityID, p.Name, p.Role, p.Email, p.Phone, p.Notes, p.CopyDocs, now, now)
			if err != nil {
				return err
			}
			p.ID, err = res.LastInsertId()
			return err
		}
		res, err := tx.Exec(`UPDATE contact_persons SET name=?, role=?, email=?, phone=?, notes=?, copy_docs=?, updated_at=?
			WHERE id=? AND entity=? AND entity_id=?`, p.Name, p.Role, p.Email, p.Phone, p.Notes, p.CopyDocs, now, p.ID, p.Entity, p.EntityID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeletePerson löscht einen Ansprechpartner (DSGVO: Daten sind danach weg; versendete Dokumente behalten ihr Protokoll).
func (s *Store) DeletePerson(id int64) (*Person, error) {
	p, err := s.Person(id)
	if err != nil {
		return nil, err
	}
	_, err = s.db.Exec("DELETE FROM contact_persons WHERE id = ?", id)
	return p, err
}

// personMatch ist eine Bedingung „ein Ansprechpartner des Kontakts passt zu q“ für die Suche (Spalte idCol).
func personMatch(entity, idCol, q string) (string, []any) {
	cond, args := textMatch(q, "", "cp.name", "cp.role", "cp.email", "cp.phone")
	return "EXISTS (SELECT 1 FROM contact_persons cp WHERE cp.entity = '" + entity + "' AND cp.entity_id = " + idCol + " AND " + cond + ")", args
}
