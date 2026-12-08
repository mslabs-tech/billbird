package store

import (
	"database/sql"
	"errors"
	"time"
)

// ProcDocVersion ist eine gespeicherte Fassung der Verfahrensdokumentation.
type ProcDocVersion struct {
	ID        int64
	CreatedAt string
	Actor     string
	ValidFrom string
	Answers   string // JSON
	Document  string // erzeugter Text
}

// SaveProcDoc legt eine neue Version an. Unveränderter Text erzeugt keine neue
// Version (ok = false). Ältere Versionen bleiben erhalten (GoBD: Änderungen der
// Verfahrensdokumentation müssen nachvollziehbar sein).
func (s *Store) SaveProcDoc(actor, validFrom, answers, document string) (v *ProcDocVersion, ok bool, err error) {
	if _, err := time.Parse("2006-01-02", validFrom); err != nil {
		return nil, false, invalidf("„Gültig ab“ ist kein gültiges Datum")
	}
	if last, err := s.LatestProcDoc(); err == nil && last.Document == document && last.ValidFrom == validFrom {
		return last, false, nil
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, false, err
	}
	v = &ProcDocVersion{CreatedAt: nowTS(), Actor: actor, ValidFrom: validFrom, Answers: answers, Document: document}
	res, err := s.db.Exec("INSERT INTO procdoc_versions(created_at, actor, valid_from, answers, document) VALUES(?,?,?,?,?)",
		v.CreatedAt, v.Actor, v.ValidFrom, v.Answers, v.Document)
	if err != nil {
		return nil, false, err
	}
	v.ID, err = res.LastInsertId()
	return v, true, err
}

const procCols = "id, created_at, actor, valid_from, answers, document"

func scanProc(sc scanner) (*ProcDocVersion, error) {
	v := &ProcDocVersion{}
	err := sc.Scan(&v.ID, &v.CreatedAt, &v.Actor, &v.ValidFrom, &v.Answers, &v.Document)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}

func (s *Store) LatestProcDoc() (*ProcDocVersion, error) {
	return scanProc(s.db.QueryRow("SELECT " + procCols + " FROM procdoc_versions ORDER BY id DESC LIMIT 1"))
}

func (s *Store) ProcDoc(id int64) (*ProcDocVersion, error) {
	return scanProc(s.db.QueryRow("SELECT "+procCols+" FROM procdoc_versions WHERE id = ?", id))
}

// ProcDocVersions listet alle Versionen, neueste zuerst (ohne Text).
func (s *Store) ProcDocVersions() ([]ProcDocVersion, error) {
	rows, err := s.db.Query("SELECT id, created_at, actor, valid_from FROM procdoc_versions ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProcDocVersion
	for rows.Next() {
		var v ProcDocVersion
		if err := rows.Scan(&v.ID, &v.CreatedAt, &v.Actor, &v.ValidFrom); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ProcDocFacts sind Angaben, die das Programm über sich selbst kennt.
type ProcDocFacts struct {
	Users        int
	UsersTOTP    int
	UsersReader  int // Benutzer mit Lesezugang
	PortalLinks  int // aktive Links im Kundenportal
	APITokens    int
	Rules        int
	ExpenseRules int
	Categories   int
	FirstInvoice string // Datum der ersten festgeschriebenen Rechnung
}

func (s *Store) ProcDocFacts() (ProcDocFacts, error) {
	var f ProcDocFacts
	err := s.db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM users),
		(SELECT COUNT(*) FROM users WHERE totp_secret <> ''),
		(SELECT COUNT(*) FROM users WHERE role <> 'admin'),
		(SELECT COUNT(*) FROM portal_links WHERE revoked_at = '' AND (expires_on = '' OR expires_on >= ?1)),
		(SELECT COUNT(*) FROM api_tokens),
		(SELECT COUNT(*) FROM rules),
		(SELECT COUNT(*) FROM expense_rules),
		(SELECT COUNT(*) FROM categories WHERE archived = 0),
		COALESCE((SELECT MIN(issue_date) FROM invoices WHERE finalized_at IS NOT NULL), '')`, Today()).
		Scan(&f.Users, &f.UsersTOTP, &f.UsersReader, &f.PortalLinks, &f.APITokens, &f.Rules, &f.ExpenseRules, &f.Categories, &f.FirstInvoice)
	return f, err
}
