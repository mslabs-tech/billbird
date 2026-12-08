package store

import (
	"database/sql"
	"errors"
)

// PendingSend ist eine festgeschriebene Rechnung, die automatisch versendet werden
// sollte, bei der das aber nicht ging (keine E-Mail-Adresse, Mailserver nicht erreichbar …).
// Der Eintrag verschwindet, sobald die Rechnung versendet ist oder der Nutzer ihn verwirft.
type PendingSend struct {
	InvoiceID int64
	Number    string
	CustName  string
	Problem   string
	CreatedAt string
}

// AddPendingSend merkt eine nicht versendete Rechnung vor (ein Eintrag je Rechnung,
// ein neuer Fehler ersetzt den alten). Nur für festgeschriebene, noch nicht versendete Rechnungen.
func (s *Store) AddPendingSend(invoiceID int64, problem string) error {
	res, err := s.db.Exec(`INSERT INTO pending_sends(invoice_id, problem, created_at)
		SELECT id, ?, ? FROM invoices WHERE id = ? AND finalized_at IS NOT NULL AND COALESCE(sent_at, '') = ''
		ON CONFLICT(invoice_id) DO UPDATE SET problem = excluded.problem`, problem, nowTS(), invoiceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return invalidf("die Rechnung ist nicht festgeschrieben oder schon versendet")
	}
	return nil
}

// PendingSends liefert die offenen Einträge, älteste zuerst; stornierte Rechnungen
// brauchen keinen Versand mehr und fehlen.
func (s *Store) PendingSends() ([]PendingSend, error) {
	rows, err := s.db.Query(`SELECT p.invoice_id, i.number, i.cust_name, p.problem, p.created_at FROM pending_sends p
		JOIN invoices i ON i.id = p.invoice_id WHERE i.status <> 'cancelled' ORDER BY p.created_at, p.invoice_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingSend
	for rows.Next() {
		var p PendingSend
		if err := rows.Scan(&p.InvoiceID, &p.Number, &p.CustName, &p.Problem, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PendingSendFor liefert den offenen Eintrag einer Rechnung (ErrNotFound ohne Eintrag).
func (s *Store) PendingSendFor(invoiceID int64) (*PendingSend, error) {
	var p PendingSend
	err := s.db.QueryRow(`SELECT p.invoice_id, i.number, i.cust_name, p.problem, p.created_at FROM pending_sends p
		JOIN invoices i ON i.id = p.invoice_id WHERE p.invoice_id = ? AND i.status <> 'cancelled'`, invoiceID).
		Scan(&p.InvoiceID, &p.Number, &p.CustName, &p.Problem, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &p, err
}

// DismissPendingSend verwirft den Hinweis (z. B. Rechnung per Post geschickt).
func (s *Store) DismissPendingSend(invoiceID int64) error {
	_, err := s.db.Exec("DELETE FROM pending_sends WHERE invoice_id = ?", invoiceID)
	return err
}
