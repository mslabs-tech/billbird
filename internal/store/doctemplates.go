package store

import (
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

// Textvorlagen (Tabelle doc_templates): je Dokumentart (Rechnung, Angebot) beliebig viele benannte Sätze aus
// Betreff, Einleitung und Schlusstext. Eine Vorlage füllt nur die Felder eines Entwurfs vor; gespeichert wird der
// Text im Dokument selbst, eine spätere Änderung der Vorlage wirkt nicht auf vorhandene Dokumente.

// DocTemplate ist eine Textvorlage.
type DocTemplate struct {
	ID        int64
	Kind      string // invoice | quote
	Name      string
	Subject   string
	Intro     string
	Closing   string
	CreatedAt string
	UpdatedAt string
}

// DocTemplateKinds benennt die Dokumentarten mit Vorlagen.
var DocTemplateKinds = map[string]string{"invoice": "Rechnung", "quote": "Angebot"}

const maxTemplateText = 10000

func (t *DocTemplate) clean() error {
	t.Name, t.Subject = strings.TrimSpace(t.Name), strings.TrimSpace(t.Subject)
	switch {
	case DocTemplateKinds[t.Kind] == "":
		return invalidf("unbekannte Dokumentart")
	case t.Name == "":
		return invalidf("Bitte einen Namen für die Vorlage angeben.")
	case utf8.RuneCountInString(t.Name) > 80:
		return invalidf("Der Name ist zu lang (höchstens 80 Zeichen).")
	case utf8.RuneCountInString(t.Subject) > 200:
		return invalidf("Der Betreff ist zu lang (höchstens 200 Zeichen).")
	case utf8.RuneCountInString(t.Intro) > maxTemplateText || utf8.RuneCountInString(t.Closing) > maxTemplateText:
		return invalidf("Einleitung und Schlusstext dürfen höchstens %d Zeichen haben.", maxTemplateText)
	case t.Subject == "" && strings.TrimSpace(t.Intro) == "" && strings.TrimSpace(t.Closing) == "":
		return invalidf("Die Vorlage ist leer – bitte Betreff, Einleitung oder Schlusstext ausfüllen.")
	}
	return nil
}

// SaveDocTemplate legt eine Vorlage an (ID 0) oder ändert sie. Namen sind je Dokumentart eindeutig.
func (s *Store) SaveDocTemplate(t *DocTemplate) error {
	if err := t.clean(); err != nil {
		return err
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM doc_templates WHERE kind = ? AND name = ? AND id != ?", t.Kind, t.Name, t.ID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return invalidf("Es gibt schon eine Vorlage „%s“ für %s.", t.Name, DocTemplateKinds[t.Kind])
	}
	now := nowTS()
	t.UpdatedAt = now
	if t.ID == 0 {
		t.CreatedAt = now
		res, err := s.db.Exec("INSERT INTO doc_templates(kind, name, subject, intro, closing, created_at, updated_at) VALUES(?,?,?,?,?,?,?)",
			t.Kind, t.Name, t.Subject, t.Intro, t.Closing, t.CreatedAt, t.UpdatedAt)
		if err != nil {
			return err
		}
		t.ID, err = res.LastInsertId()
		return err
	}
	// die Dokumentart einer Vorlage bleibt fest
	res, err := s.db.Exec("UPDATE doc_templates SET name = ?, subject = ?, intro = ?, closing = ?, updated_at = ? WHERE id = ? AND kind = ?",
		t.Name, t.Subject, t.Intro, t.Closing, t.UpdatedAt, t.ID, t.Kind)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DocTemplate(id int64) (*DocTemplate, error) {
	t := &DocTemplate{}
	err := s.db.QueryRow("SELECT id, kind, name, subject, intro, closing, created_at, updated_at FROM doc_templates WHERE id = ?", id).
		Scan(&t.ID, &t.Kind, &t.Name, &t.Subject, &t.Intro, &t.Closing, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

// DocTemplates liefert die Vorlagen einer Dokumentart ("" = alle), nach Art und Name sortiert.
func (s *Store) DocTemplates(kind string) ([]DocTemplate, error) {
	rows, err := s.db.Query(`SELECT id, kind, name, subject, intro, closing, created_at, updated_at FROM doc_templates
		WHERE ? = '' OR kind = ? ORDER BY kind, name COLLATE NOCASE`, kind, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DocTemplate
	for rows.Next() {
		var t DocTemplate
		if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Subject, &t.Intro, &t.Closing, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteDocTemplate löscht eine Vorlage; Dokumente, die mit ihr erstellt wurden, behalten ihre Texte.
func (s *Store) DeleteDocTemplate(id int64) (*DocTemplate, error) {
	t, err := s.DocTemplate(id)
	if err != nil {
		return nil, err
	}
	_, err = s.db.Exec("DELETE FROM doc_templates WHERE id = ?", id)
	return t, err
}
