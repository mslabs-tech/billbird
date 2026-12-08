package store

import (
	"database/sql"
	"errors"
	"time"
)

// Kundenportal: geheime Links, über die Kunden ihre Dokumente ohne Anmeldung abrufen. Gespeichert wird nur der Hash
// des Tokens; ein Link gilt bis zum Widerruf bzw. bis einschließlich expires_on.
//
//   - customer: alle festgeschriebenen Rechnungen und Stornorechnungen, ausgestellten Angebote und Mahnungen des Kunden
//   - invoice, quote, dunning: genau dieses Dokument (bei einer Mahnung zusätzlich die gemahnte Rechnung)

// Arten von Portal-Links.
const (
	PortalCustomer = "customer"
	PortalInvoice  = "invoice"
	PortalQuote    = "quote"
	PortalDunning  = "dunning"
)

type PortalLink struct {
	ID         int64
	Kind       string
	TargetID   int64 // Kunde, Rechnung, Angebot oder Mahnung je nach Kind
	CustomerID int64 // Kunde des Links bzw. des Dokuments
	ExpiresOn  string
	CreatedAt  string
	CreatedBy  string
	RevokedAt  string
	LastUsedAt string
	Uses       int64
	Label      string // Kundenname bzw. Dokumentnummer
	CustName   string
}

// Active meldet einen nicht widerrufenen, nicht abgelaufenen Link.
func (l *PortalLink) Active(today string) bool {
	return l.RevokedAt == "" && (l.ExpiresOn == "" || l.ExpiresOn >= today)
}

// KindLabel benennt die Art des Links.
func (l *PortalLink) KindLabel() string {
	switch l.Kind {
	case PortalCustomer:
		return "alle Dokumente"
	case PortalInvoice:
		return "Rechnung"
	case PortalQuote:
		return "Angebot"
	case PortalDunning:
		return "Mahnung"
	}
	return l.Kind
}

var portalTarget = map[string]string{PortalCustomer: "customer_id", PortalInvoice: "invoice_id", PortalQuote: "quote_id", PortalDunning: "dunning_id"}

// CreatePortalLink speichert einen Link mit dem Hash seines Tokens. Das Ziel muss existieren und abrufbar sein:
// Rechnungen festgeschrieben, Angebote ausgestellt.
func (s *Store) CreatePortalLink(kind string, target int64, expiresOn, hash, actor string) (*PortalLink, error) {
	col, ok := portalTarget[kind]
	if !ok {
		return nil, invalidf("unbekannte Art von Link")
	}
	if expiresOn != "" {
		if _, err := time.Parse("2006-01-02", expiresOn); err != nil {
			return nil, invalidf("Ablaufdatum ungültig")
		}
		if expiresOn < Today() {
			return nil, invalidf("Ablaufdatum liegt in der Vergangenheit")
		}
	}
	var check string
	switch kind {
	case PortalCustomer:
		check = "SELECT COUNT(*) FROM customers WHERE id = ?"
	case PortalInvoice:
		check = "SELECT COUNT(*) FROM invoices WHERE id = ? AND finalized_at IS NOT NULL"
	case PortalQuote:
		check = "SELECT COUNT(*) FROM quotes WHERE id = ? AND issued_at IS NOT NULL"
	case PortalDunning:
		check = "SELECT COUNT(*) FROM dunnings WHERE id = ?"
	}
	var id int64
	err := s.withTx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(check, target).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if kind == PortalInvoice || kind == PortalQuote {
				return invalidf("Links gibt es nur für festgeschriebene Rechnungen und ausgestellte Angebote")
			}
			return ErrNotFound
		}
		res, err := tx.Exec("INSERT INTO portal_links(token_hash, kind, "+col+", expires_on, created_at, created_by) VALUES(?, ?, ?, ?, ?, ?)",
			hash, kind, target, expiresOn, nowTS(), actor)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.PortalLink(id)
}

const portalCols = `l.id, l.kind, COALESCE(l.customer_id, l.invoice_id, l.quote_id, l.dunning_id),
	COALESCE(l.customer_id, i.customer_id, q.customer_id, di.customer_id, 0), l.expires_on, l.created_at, l.created_by,
	l.revoked_at, l.last_used_at, l.uses,
	COALESCE(c.name, i.number, q.number, di.number, ''), COALESCE(c.name, i.cust_name, q.cust_name, di.cust_name, '')
	FROM portal_links l
	LEFT JOIN customers c ON c.id = l.customer_id
	LEFT JOIN invoices i ON i.id = l.invoice_id
	LEFT JOIN quotes q ON q.id = l.quote_id
	LEFT JOIN dunnings d ON d.id = l.dunning_id
	LEFT JOIN invoices di ON di.id = d.invoice_id`

func scanPortalLink(sc interface{ Scan(...any) error }) (*PortalLink, error) {
	l := &PortalLink{}
	err := sc.Scan(&l.ID, &l.Kind, &l.TargetID, &l.CustomerID, &l.ExpiresOn, &l.CreatedAt, &l.CreatedBy, &l.RevokedAt,
		&l.LastUsedAt, &l.Uses, &l.Label, &l.CustName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return l, err
}

func (s *Store) PortalLink(id int64) (*PortalLink, error) {
	return scanPortalLink(s.db.QueryRow("SELECT "+portalCols+" WHERE l.id = ?", id))
}

// PortalLinkByHash liefert einen gültigen Link (nicht widerrufen, nicht abgelaufen), sonst ErrNotFound.
func (s *Store) PortalLinkByHash(hash string) (*PortalLink, error) {
	l, err := scanPortalLink(s.db.QueryRow("SELECT "+portalCols+" WHERE l.token_hash = ?", hash))
	if err != nil {
		return nil, err
	}
	if !l.Active(Today()) {
		return nil, ErrNotFound
	}
	return l, nil
}

// TouchPortalLink zählt einen Abruf.
func (s *Store) TouchPortalLink(id int64) error {
	_, err := s.db.Exec("UPDATE portal_links SET last_used_at = ?, uses = uses + 1 WHERE id = ?", nowTS(), id)
	return err
}

// RevokePortalLink widerruft einen Link endgültig.
func (s *Store) RevokePortalLink(id int64) (*PortalLink, error) {
	res, err := s.db.Exec("UPDATE portal_links SET revoked_at = ? WHERE id = ? AND revoked_at = ''", nowTS(), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.PortalLink(id)
}

// RevokeAllPortalLinks widerruft alle aktiven Links (z. B. nach einem Versehen); liefert die Anzahl.
func (s *Store) RevokeAllPortalLinks() (int64, error) {
	res, err := s.db.Exec("UPDATE portal_links SET revoked_at = ? WHERE revoked_at = ''", nowTS())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PortalLinkFilter wählt Links für Listen aus; Kind und TargetID zusammen grenzen auf ein Ziel ein.
type PortalLinkFilter struct {
	Kind       string
	TargetID   int64
	CustomerID int64 // alle Links zu Dokumenten dieses Kunden und zum Kunden selbst
	ActiveOnly bool
}

func (s *Store) PortalLinks(f PortalLinkFilter) ([]PortalLink, error) {
	q := "SELECT " + portalCols + " WHERE 1=1"
	var args []any
	if col, ok := portalTarget[f.Kind]; ok && f.TargetID > 0 {
		q += " AND l.kind = ? AND l." + col + " = ?"
		args = append(args, f.Kind, f.TargetID)
	}
	if f.CustomerID > 0 {
		q += " AND COALESCE(l.customer_id, i.customer_id, q.customer_id, di.customer_id) = ?"
		args = append(args, f.CustomerID)
	}
	if f.ActiveOnly {
		q += " AND l.revoked_at = '' AND (l.expires_on = '' OR l.expires_on >= ?)"
		args = append(args, Today())
	}
	q += " ORDER BY l.id DESC LIMIT 500"
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PortalLink
	for rows.Next() {
		l, err := scanPortalLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

// PortalDocs sind die über einen Link abrufbaren Dokumente.
type PortalDocs struct {
	Invoices []Invoice
	Quotes   []Quote
	Dunnings []DunningDoc
}

// DunningDoc ist eine Mahnung mit Nummer der gemahnten Rechnung.
type DunningDoc struct {
	Dunning
	InvoiceNumber string
}

// PortalDocuments ermittelt die Dokumente eines Links – nur festgeschriebene bzw. ausgestellte.
func (s *Store) PortalDocuments(l *PortalLink) (*PortalDocs, error) {
	docs := &PortalDocs{}
	var invIDs []int64
	switch l.Kind {
	case PortalCustomer:
		invs, err := s.Invoices(InvoiceFilter{CustomerID: l.TargetID, Limit: -1})
		if err != nil {
			return nil, err
		}
		for _, inv := range invs {
			if inv.FinalizedAt != "" {
				docs.Invoices = append(docs.Invoices, inv)
				invIDs = append(invIDs, inv.ID)
			}
		}
		qs, err := s.Quotes(QuoteFilter{CustomerID: l.TargetID, Limit: -1})
		if err != nil {
			return nil, err
		}
		for _, q := range qs {
			if q.Status != "draft" {
				docs.Quotes = append(docs.Quotes, q)
			}
		}
	case PortalInvoice:
		inv, err := s.Invoice(l.TargetID)
		if err != nil {
			return nil, err
		}
		if inv.FinalizedAt != "" {
			docs.Invoices = append(docs.Invoices, *inv)
		}
	case PortalQuote:
		q, err := s.Quote(l.TargetID)
		if err != nil {
			return nil, err
		}
		if q.Status != "draft" {
			docs.Quotes = append(docs.Quotes, *q)
		}
	case PortalDunning:
		d, err := s.Dunning(l.TargetID)
		if err != nil {
			return nil, err
		}
		inv, err := s.Invoice(d.InvoiceID)
		if err != nil {
			return nil, err
		}
		docs.Invoices = append(docs.Invoices, *inv)
		docs.Dunnings = append(docs.Dunnings, DunningDoc{Dunning: *d, InvoiceNumber: inv.Number})
	}
	if l.Kind == PortalCustomer {
		for i, id := range invIDs {
			ds, err := s.Dunnings(id)
			if err != nil {
				return nil, err
			}
			for _, d := range ds {
				docs.Dunnings = append(docs.Dunnings, DunningDoc{Dunning: d, InvoiceNumber: docs.Invoices[i].Number})
			}
		}
	}
	return docs, nil
}
