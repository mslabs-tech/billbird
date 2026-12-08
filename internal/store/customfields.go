package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

// Eigene Datenfelder an Kontakten (Tabellen custom_fields, custom_values). Felder werden je Kontaktart
// (Kunde, Lieferant) angelegt; Kundenfelder mit OnDocuments erscheinen im Infoblock von Rechnung und Angebot.
// Rechnungen und Angebote speichern die Werte beim Übernehmen des Kunden (cust_fields), wie die Anschrift.

// CustomField ist die Definition eines eigenen Felds.
type CustomField struct {
	ID          int64
	Entity      string // customer | supplier
	Label       string
	OnDocuments bool
	Position    int
	Uses        int // Kontakte mit einem Wert
}

// FieldValue ist ein Feld mit dem Wert eines Kontakts.
type FieldValue struct {
	CustomField
	Value string
}

// DocField ist ein Feld, wie es auf einem Dokument steht.
type DocField struct {
	Label string `json:"l"`
	Value string `json:"v"`
}

// Grenzen: Auf Dokumenten ist im Infoblock nur Platz für kurze Angaben und wenige Zeilen.
const (
	MaxFieldLabel    = 20
	MaxFieldValue    = 200
	MaxDocFieldValue = 30
	MaxDocFields     = 3
	MaxFieldsPerKind = 20
)

var fieldEntities = map[string]string{"customer": "Kunden", "supplier": "Lieferanten"}

// docFieldsSQL liefert die Dokumentfelder eines Kunden (Tabelle customers ohne Alias) als JSON.
const docFieldsSQL = `COALESCE((SELECT json_group_array(json_object('l', x.label, 'v', x.value)) FROM (
	SELECT f.label, v.value FROM custom_fields f JOIN custom_values v ON v.field_id = f.id
	WHERE f.entity = 'customer' AND f.on_documents = 1 AND v.entity_id = customers.id AND v.value <> ''
	ORDER BY f.position, f.id) x), '[]')`

// DecodeDocFields liest die gespeicherten Dokumentfelder ("" bzw. "[]" = keine).
func DecodeDocFields(s string) []DocField {
	if s == "" || s == "[]" {
		return nil
	}
	var out []DocField
	if json.Unmarshal([]byte(s), &out) != nil {
		return nil
	}
	return out
}

// DocFields sind die Kundenfelder, die auf Rechnung bzw. Angebot stehen.
func (i *Invoice) DocFields() []DocField { return DecodeDocFields(i.CustFields) }

func normFields(s string) string {
	if s == "[]" {
		return ""
	}
	return s
}

// CustomFields liefert die Felder einer Kontaktart ("" = alle) mit Zahl der Kontakte, die einen Wert haben.
func (s *Store) CustomFields(entity string) ([]CustomField, error) {
	rows, err := s.db.Query(`SELECT f.id, f.entity, f.label, f.on_documents, f.position,
		(SELECT COUNT(*) FROM custom_values v WHERE v.field_id = f.id AND v.value <> '')
		FROM custom_fields f WHERE ? = '' OR f.entity = ? ORDER BY f.entity, f.position, f.id`, entity, entity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CustomField
	for rows.Next() {
		var f CustomField
		if err := rows.Scan(&f.ID, &f.Entity, &f.Label, &f.OnDocuments, &f.Position, &f.Uses); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) CustomField(id int64) (*CustomField, error) {
	f := &CustomField{}
	err := s.db.QueryRow(`SELECT id, entity, label, on_documents, position,
		(SELECT COUNT(*) FROM custom_values v WHERE v.field_id = custom_fields.id AND v.value <> '') FROM custom_fields WHERE id = ?`, id).
		Scan(&f.ID, &f.Entity, &f.Label, &f.OnDocuments, &f.Position, &f.Uses)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return f, err
}

// SaveCustomField legt ein Feld an (ID 0) oder ändert Bezeichnung, Reihenfolge und Anzeige auf Dokumenten.
// Die Kontaktart eines Felds bleibt fest.
func (s *Store) SaveCustomField(f *CustomField) error {
	f.Label = strings.Join(strings.Fields(f.Label), " ")
	switch {
	case f.ID == 0 && fieldEntities[f.Entity] == "":
		return invalidf("unbekannte Kontaktart")
	case f.Label == "":
		return invalidf("Bitte eine Bezeichnung angeben.")
	case utf8.RuneCountInString(f.Label) > MaxFieldLabel:
		return invalidf("Die Bezeichnung ist zu lang (höchstens %d Zeichen – sie muss in den Infoblock passen).", MaxFieldLabel)
	case f.Position < 0 || f.Position > 999:
		return invalidf("Reihenfolge: 0 bis 999.")
	}
	return s.withTx(func(tx *sql.Tx) error {
		if f.ID > 0 {
			var entity string
			if err := tx.QueryRow("SELECT entity FROM custom_fields WHERE id = ?", f.ID).Scan(&entity); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrNotFound
				}
				return err
			}
			f.Entity = entity
		}
		if f.OnDocuments && f.Entity != "customer" {
			return invalidf("Auf Rechnungen und Angeboten können nur Kundenfelder stehen.")
		}
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM custom_fields WHERE entity = ? AND label = ? COLLATE NOCASE AND id != ?", f.Entity, f.Label, f.ID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return invalidf("Es gibt schon ein Feld „%s“ für %s.", f.Label, fieldEntities[f.Entity])
		}
		if f.OnDocuments {
			if err := tx.QueryRow("SELECT COUNT(*) FROM custom_fields WHERE entity = 'customer' AND on_documents = 1 AND id != ?", f.ID).Scan(&n); err != nil {
				return err
			}
			if n >= MaxDocFields {
				return invalidf("Auf Dokumenten können höchstens %d eigene Felder stehen (Platz im Infoblock).", MaxDocFields)
			}
			// vorhandene Werte müssen auf das Dokument passen
			if err := tx.QueryRow("SELECT COUNT(*) FROM custom_values WHERE field_id = ? AND length(value) > ?", f.ID, MaxDocFieldValue).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return invalidf("%d Kunde(n) haben in diesem Feld mehr als %d Zeichen – das passt nicht in den Infoblock. Bitte erst kürzen.", n, MaxDocFieldValue)
			}
		}
		if f.ID == 0 {
			if err := tx.QueryRow("SELECT COUNT(*) FROM custom_fields WHERE entity = ?", f.Entity).Scan(&n); err != nil {
				return err
			}
			if n >= MaxFieldsPerKind {
				return invalidf("Höchstens %d eigene Felder je Kontaktart.", MaxFieldsPerKind)
			}
			res, err := tx.Exec("INSERT INTO custom_fields(entity, label, on_documents, position, created_at) VALUES(?,?,?,?,?)",
				f.Entity, f.Label, f.OnDocuments, f.Position, nowTS())
			if err != nil {
				return err
			}
			f.ID, err = res.LastInsertId()
			return err
		}
		_, err := tx.Exec("UPDATE custom_fields SET label = ?, on_documents = ?, position = ? WHERE id = ?", f.Label, f.OnDocuments, f.Position, f.ID)
		return err
	})
}

// DeleteCustomField löscht ein Feld mit allen Werten. Rechnungen und Angebote behalten die übernommenen Werte.
func (s *Store) DeleteCustomField(id int64) (*CustomField, error) {
	f, err := s.CustomField(id)
	if err != nil {
		return nil, err
	}
	err = s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM custom_values WHERE field_id = ?", id); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM custom_fields WHERE id = ?", id)
		return err
	})
	return f, err
}

// FieldValues liefert alle Felder einer Kontaktart mit den Werten eines Kontakts (id 0 = leere Werte).
func (s *Store) FieldValues(entity string, id int64) ([]FieldValue, error) {
	fields, err := s.CustomFields(entity)
	if err != nil {
		return nil, err
	}
	out := make([]FieldValue, len(fields))
	for k, f := range fields {
		out[k].CustomField = f
		if id > 0 {
			err := s.db.QueryRow("SELECT value FROM custom_values WHERE field_id = ? AND entity_id = ?", f.ID, id).Scan(&out[k].Value)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
	}
	return out, nil
}

// CheckFieldValues prüft Werte (Feld-ID → Wert) für eine Kontaktart, bevor der Kontakt gespeichert wird.
func (s *Store) CheckFieldValues(entity string, values map[int64]string) error {
	fields, err := s.CustomFields(entity)
	if err != nil {
		return err
	}
	byID := map[int64]CustomField{}
	for _, f := range fields {
		byID[f.ID] = f
	}
	for id, v := range values {
		f, ok := byID[id]
		if !ok {
			return invalidf("unbekanntes Feld")
		}
		n := utf8.RuneCountInString(strings.TrimSpace(v))
		if n > MaxFieldValue {
			return invalidf("%s: höchstens %d Zeichen.", f.Label, MaxFieldValue)
		}
		if f.OnDocuments && n > MaxDocFieldValue {
			return invalidf("%s: höchstens %d Zeichen, weil das Feld auf Rechnungen und Angeboten steht.", f.Label, MaxDocFieldValue)
		}
		if strings.ContainsAny(v, "\r\n") {
			return invalidf("%s: bitte ohne Zeilenumbruch.", f.Label)
		}
	}
	return nil
}

// SaveFieldValues speichert die Werte eines Kontakts (leer = Wert entfernen). Vorher CheckFieldValues aufrufen.
func (s *Store) SaveFieldValues(entity string, id int64, values map[int64]string) error {
	if err := s.CheckFieldValues(entity, values); err != nil {
		return err
	}
	return s.withTx(func(tx *sql.Tx) error {
		for fid, v := range values {
			v = strings.TrimSpace(v)
			if v == "" {
				if _, err := tx.Exec("DELETE FROM custom_values WHERE field_id = ? AND entity_id = ?", fid, id); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(`INSERT INTO custom_values(field_id, entity_id, value) VALUES(?,?,?)
				ON CONFLICT(field_id, entity_id) DO UPDATE SET value = excluded.value`, fid, id, v); err != nil {
				return err
			}
		}
		return nil
	})
}
