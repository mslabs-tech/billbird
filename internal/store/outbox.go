package store

import (
	"strings"
)

// Postausgang: jede versendete (oder vergeblich versuchte) E-Mail mit einem Dokument. Das Protokoll ist Teil der
// Nachvollziehbarkeit (GoBD: Geschäftsbriefe) und wird nie geändert oder gelöscht.

// EmailLog ist ein Eintrag im Versandprotokoll.
type EmailLog struct {
	ID          int64
	DocKind     string // invoice | dunning | quote | "" (alter Eintrag: Rechnung oder Mahnung)
	InvoiceID   int64
	QuoteID     int64
	DunningID   int64
	Recipient   string // An, kommagetrennt
	Cc          string
	Bcc         string
	Attachments string // Dateinamen, kommagetrennt
	Subject     string
	SentAt      string
	Error       string // leer = versendet
	Actor       string

	DocNumber string // Nummer der Rechnung bzw. des Angebots (für die Liste)
	CustName  string
}

// LogEmail schreibt einen Eintrag ins Versandprotokoll.
func (s *Store) LogEmail(e EmailLog) error {
	_, err := s.db.Exec(`INSERT INTO email_log(doc_kind, invoice_id, quote_id, dunning_id, recipient, cc, bcc, attachments, subject, sent_at, error, actor)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.DocKind, nullID(e.InvoiceID), nullID(e.QuoteID), nullID(e.DunningID), e.Recipient, e.Cc, e.Bcc, e.Attachments, e.Subject,
		nowTS(), e.Error, e.Actor)
	return err
}

const emailLogCols = `l.id, l.doc_kind, COALESCE(l.invoice_id,0), COALESCE(l.quote_id,0), COALESCE(l.dunning_id,0), l.recipient, l.cc, l.bcc,
	l.attachments, l.subject, l.sent_at, l.error, l.actor, COALESCE(i.number, q.number, ''), COALESCE(i.cust_name, q.cust_name, '')
	FROM email_log l LEFT JOIN invoices i ON i.id = l.invoice_id LEFT JOIN quotes q ON q.id = l.quote_id`

func (s *Store) emailLogs(where string, args ...any) ([]EmailLog, error) {
	rows, err := s.db.Query("SELECT "+emailLogCols+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmailLog
	for rows.Next() {
		var e EmailLog
		if err := rows.Scan(&e.ID, &e.DocKind, &e.InvoiceID, &e.QuoteID, &e.DunningID, &e.Recipient, &e.Cc, &e.Bcc,
			&e.Attachments, &e.Subject, &e.SentAt, &e.Error, &e.Actor, &e.DocNumber, &e.CustName); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EmailLogs liefert das Versandprotokoll einer Rechnung (Rechnung und Mahnungen), neueste zuerst.
func (s *Store) EmailLogs(invoiceID int64) ([]EmailLog, error) {
	return s.emailLogs("WHERE l.invoice_id = ? ORDER BY l.id DESC", invoiceID)
}

// QuoteEmailLogs liefert das Versandprotokoll eines Angebots, neueste zuerst.
func (s *Store) QuoteEmailLogs(quoteID int64) ([]EmailLog, error) {
	return s.emailLogs("WHERE l.quote_id = ? ORDER BY l.id DESC", quoteID)
}

// OutboxFilter wählt Einträge im Postausgang.
type OutboxFilter struct {
	Year   string // JJJJ, leer = alle
	Kind   string // invoice | dunning | quote, leer = alle
	Failed bool   // nur fehlgeschlagene
	Query  string // Empfänger, Betreff, Nummer oder Kunde
	Limit  int    // 0 = 500
}

// Outbox liefert die Einträge des Postausgangs, neueste zuerst.
func (s *Store) Outbox(f OutboxFilter) ([]EmailLog, error) {
	var where []string
	var args []any
	if f.Year != "" {
		where = append(where, "substr(l.sent_at,1,4) = ?")
		args = append(args, f.Year)
	}
	switch f.Kind {
	case "invoice", "dunning", "quote":
		where = append(where, "l.doc_kind = ?")
		args = append(args, f.Kind)
	}
	if f.Failed {
		where = append(where, "l.error <> ''")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := likeArg(q)
		where = append(where, `(l.recipient LIKE ? ESCAPE '\' OR l.cc LIKE ? ESCAPE '\' OR l.subject LIKE ? ESCAPE '\'
			OR COALESCE(i.number, q.number, '') LIKE ? ESCAPE '\' OR COALESCE(i.cust_name, q.cust_name, '') LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like, like)
	}
	sql := ""
	if len(where) > 0 {
		sql = "WHERE " + strings.Join(where, " AND ")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 500
	}
	args = append(args, limit)
	return s.emailLogs(sql+" ORDER BY l.sent_at DESC, l.id DESC LIMIT ?", args...)
}

// OutboxYears sind die Jahre mit Einträgen, neueste zuerst.
func (s *Store) OutboxYears() ([]string, error) {
	rows, err := s.db.Query("SELECT DISTINCT substr(sent_at,1,4) FROM email_log ORDER BY 1 DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var y string
		rows.Scan(&y)
		out = append(out, y)
	}
	return out, rows.Err()
}
