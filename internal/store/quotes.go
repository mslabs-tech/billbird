package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Angebote: Entwurf → ausgestellt („offen“, mit Nummer und unveränderlichem PDF) → angenommen oder abgelehnt →
// berechnet (Rechnungsentwurf aus dem Angebot). Ein Angebot ist kein Buchungsbeleg und berührt weder EÜR noch
// Umsatzsteuer; erst die Rechnung zählt.

// Quote nutzt die Felder der Rechnung für Kopf, Positionen und Beträge (Kind = "quote", FinalizedAt = ausgestellt).
type Quote struct {
	Invoice
	ValidUntil    string // gültig bis (einschließlich)
	InvoiceID     int64  // Rechnung aus diesem Angebot
	InvoiceNumber string
	DecidedAt     string
}

// QuoteStatusLabel benennt einen Angebotsstatus.
func QuoteStatusLabel(s string) string {
	switch s {
	case "draft":
		return "Entwurf"
	case "open":
		return "offen"
	case "accepted":
		return "angenommen"
	case "declined":
		return "abgelehnt"
	case "invoiced":
		return "berechnet"
	}
	return s
}

// Expired: ausgestellt, nicht entschieden und die Gültigkeit ist abgelaufen.
func (q *Quote) Expired() bool {
	return q.Status == "open" && q.ValidUntil != "" && q.ValidUntil < Today()
}

func (q *Quote) validate() error {
	inv := q.Invoice
	inv.DueDate = "" // die Gültigkeit wird unten geprüft
	if err := inv.Validate(); err != nil {
		return err
	}
	if q.ValidUntil != "" {
		if _, err := time.Parse("2006-01-02", q.ValidUntil); err != nil {
			return invalidf("„Gültig bis“ ungültig: %s", q.ValidUntil)
		}
		if q.IssueDate != "" && q.ValidUntil < q.IssueDate {
			return invalidf("„Gültig bis“ liegt vor dem Angebotsdatum")
		}
	}
	return nil
}

const quoteCols = `q.id, COALESCE(q.number,''), q.status, COALESCE(q.customer_id,0),
	q.cust_number, q.cust_name, q.cust_contact, q.cust_street, q.cust_zip, q.cust_city, q.cust_country, q.cust_email, q.cust_vat_id, q.cust_buyer_ref,
	q.issue_date, q.valid_until, q.service_from, q.service_to, q.subject, q.intro, q.closing,
	q.small_business, q.prices_gross, q.discount_bp, q.net_cents, q.tax_cents, q.gross_cents, q.category, q.seller_snapshot,
	COALESCE(q.invoice_id,0), COALESCE(i.number,''), q.created_at, COALESCE(q.issued_at,''), COALESCE(q.decided_at,''), COALESCE(q.sent_at,''), q.cust_fields`

const quoteFrom = ` FROM quotes q LEFT JOIN invoices i ON i.id = q.invoice_id `

func scanQuote(r scanner) (*Quote, error) {
	q := &Quote{}
	q.Kind, q.Currency = "quote", "EUR"
	err := r.Scan(&q.ID, &q.Number, &q.Status, &q.CustomerID,
		&q.CustNumber, &q.CustName, &q.CustContact, &q.CustStreet, &q.CustZip, &q.CustCity, &q.CustCountry, &q.CustEmail, &q.CustVatID, &q.CustBuyerRef,
		&q.IssueDate, &q.ValidUntil, &q.ServiceFrom, &q.ServiceTo, &q.Subject, &q.Intro, &q.Closing,
		&q.SmallBusiness, &q.PricesGross, &q.DiscountBP, &q.NetCents, &q.TaxCents, &q.GrossCents, &q.Category, &q.SellerSnapshot,
		&q.InvoiceID, &q.InvoiceNumber, &q.CreatedAt, &q.FinalizedAt, &q.DecidedAt, &q.SentAt, &q.CustFields)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	q.DueDate = q.ValidUntil // für Platzhalter und PDF ({faellig} bzw. {gueltig})
	return q, err
}

func getQuote(q querier, id int64) (*Quote, error) {
	qu, err := scanQuote(q.QueryRow("SELECT "+quoteCols+quoteFrom+"WHERE q.id = ?", id))
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(`SELECT id, pos, description, quantity_milli, unit, unit_price_cents, tax_rate_bp, discount_bp, net_cents
		FROM quote_items WHERE quote_id = ? ORDER BY pos`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Pos, &it.Description, &it.QtyMilli, &it.Unit, &it.PriceCents, &it.RateBP, &it.DiscountBP, &it.NetCents); err != nil {
			return nil, err
		}
		qu.Items = append(qu.Items, it)
	}
	return qu, rows.Err()
}

func (s *Store) Quote(id int64) (*Quote, error) { return getQuote(s.db, id) }

// QuoteFilter: Status "" = alle, "expired" = abgelaufen (offen, Gültigkeit vorbei).
type QuoteFilter struct {
	Status     string
	CustomerID int64
	ProjectID  int64
	Year       string
	Q          string // wie InvoiceFilter.Q
	Limit      int
}

func (s *Store) Quotes(f QuoteFilter) ([]Quote, error) {
	var where []string
	var args []any
	switch f.Status {
	case "":
	case "expired":
		where = append(where, "q.status = 'open' AND q.valid_until <> '' AND q.valid_until < ?")
		args = append(args, Today())
	default:
		where = append(where, "q.status = ?")
		args = append(args, f.Status)
	}
	if f.CustomerID > 0 {
		where = append(where, "q.customer_id = ?")
		args = append(args, f.CustomerID)
	}
	if f.ProjectID > 0 {
		where = append(where, "q.id IN (SELECT doc_id FROM project_docs WHERE kind = 'quote' AND project_id = ?)")
		args = append(args, f.ProjectID)
	}
	if f.Year != "" {
		where = append(where, "substr(q.issue_date, 1, 4) = ?")
		args = append(args, f.Year)
	}
	if text := strings.TrimSpace(f.Q); text != "" {
		cond, a := textMatch(text, "q.gross_cents", "COALESCE(q.number,'')", "q.cust_name", "q.cust_number", "q.subject",
			"(SELECT group_concat(it.description, char(31)) FROM quote_items it WHERE it.quote_id = q.id)")
		where = append(where, cond)
		args = append(args, a...)
	}
	qs := "SELECT " + quoteCols + quoteFrom
	if len(where) > 0 {
		qs += "WHERE " + strings.Join(where, " AND ")
	}
	qs += " ORDER BY (q.issued_at IS NULL) DESC, q.issue_date DESC, q.id DESC"
	if f.Limit > 0 {
		qs += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := s.db.Query(qs, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Quote
	for rows.Next() {
		q, err := scanQuote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *q)
	}
	return out, rows.Err()
}

func insertQuoteItems(tx *sql.Tx, q *Quote) error {
	for _, it := range q.Items {
		if _, err := tx.Exec(`INSERT INTO quote_items(quote_id, pos, description, quantity_milli, unit, unit_price_cents, tax_rate_bp, discount_bp, net_cents)
			VALUES(?,?,?,?,?,?,?,?,?)`, q.ID, it.Pos, it.Description, it.QtyMilli, it.Unit, it.PriceCents, it.RateBP, it.DiscountBP, it.NetCents); err != nil {
			return err
		}
	}
	return nil
}

// SaveQuoteDraft legt einen Angebotsentwurf an (ID 0) oder speichert ihn.
func (s *Store) SaveQuoteDraft(q *Quote) error {
	q.Kind = "quote"
	if err := q.validate(); err != nil {
		return err
	}
	q.Recalc()
	return s.withTx(func(tx *sql.Tx) error {
		if err := checkInvoiceCategory(tx, &q.Invoice); err != nil {
			return err
		}
		if q.ID == 0 {
			res, err := tx.Exec(`INSERT INTO quotes(status, created_at) VALUES('draft', ?)`, nowTS())
			if err != nil {
				return err
			}
			if q.ID, err = res.LastInsertId(); err != nil {
				return err
			}
			q.Status = "draft"
		} else {
			var issued sql.NullString
			if err := tx.QueryRow("SELECT issued_at FROM quotes WHERE id = ?", q.ID).Scan(&issued); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrNotFound
				}
				return err
			}
			if issued.Valid {
				return invalidf("Das Angebot ist schon ausgestellt und kann nicht mehr geändert werden.")
			}
		}
		if _, err := tx.Exec(`UPDATE quotes SET customer_id=?, cust_number=?, cust_name=?, cust_contact=?, cust_street=?, cust_zip=?, cust_city=?,
			cust_country=?, cust_email=?, cust_vat_id=?, cust_buyer_ref=?, cust_fields=?, issue_date=?, valid_until=?, service_from=?, service_to=?, subject=?,
			intro=?, closing=?, small_business=?, prices_gross=?, discount_bp=?, net_cents=?, tax_cents=?, gross_cents=?, category=? WHERE id=?`,
			nullID(q.CustomerID), q.CustNumber, q.CustName, q.CustContact, q.CustStreet, q.CustZip, q.CustCity,
			q.CustCountry, q.CustEmail, q.CustVatID, q.CustBuyerRef, q.CustFields, q.IssueDate, q.ValidUntil, q.ServiceFrom, q.ServiceTo, q.Subject,
			q.Intro, q.Closing, q.SmallBusiness, q.PricesGross, q.DiscountBP, q.NetCents, q.TaxCents, q.GrossCents, q.Category, q.ID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM quote_items WHERE quote_id = ?", q.ID); err != nil {
			return err
		}
		return insertQuoteItems(tx, q)
	})
}

// DeleteQuoteDraft löscht einen Entwurf; ausgestellte Angebote bleiben (Trigger).
func (s *Store) DeleteQuoteDraft(id int64) error {
	res, err := s.db.Exec("DELETE FROM quotes WHERE id = ? AND issued_at IS NULL", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return invalidf("Nur Entwürfe können gelöscht werden.")
	}
	_, err = s.db.Exec("DELETE FROM project_docs WHERE kind = 'quote' AND doc_id = ?", id)
	return err
}

// QuoteRenderer erzeugt das PDF eines Angebots.
type QuoteRenderer func(q *Quote, seller Settings) ([]byte, error)

// IssueQuote stellt einen Entwurf aus: nächste Angebotsnummer, Datum (leer = heute), Gültigkeit (leer = Datum +
// Gültigkeitsdauer aus den Einstellungen), PDF einmal erzeugen – alles in einer Transaktion.
func (s *Store) IssueQuote(id int64, render QuoteRenderer) (*Quote, error) {
	var out *Quote
	err := s.withTx(func(tx *sql.Tx) error {
		q, err := getQuote(tx, id)
		if err != nil {
			return err
		}
		if q.FinalizedAt != "" {
			return invalidf("Das Angebot ist schon ausgestellt.")
		}
		if len(q.Items) == 0 {
			return invalidf("Das Angebot hat keine Positionen.")
		}
		if strings.TrimSpace(q.CustName) == "" {
			return invalidf("Kein Empfänger angegeben.")
		}
		seller, err := loadDocumentSettings(tx)
		if err != nil {
			return err
		}
		if m := seller.Missing(); len(m) > 0 {
			return invalidf("In den Einstellungen fehlen Angaben: %s", strings.Join(m, ", "))
		}
		if q.SmallBusiness != seller.SmallBusiness {
			return invalidf("Die Kleinunternehmer-Einstellung hat sich seit dem Anlegen des Entwurfs geändert – bitte den Entwurf öffnen, prüfen und speichern.")
		}
		if q.IssueDate == "" {
			q.IssueDate = Today()
		}
		issue, err := time.ParseInLocation("2006-01-02", q.IssueDate, Loc)
		if err != nil {
			return invalidf("Angebotsdatum ungültig.")
		}
		if q.ValidUntil == "" {
			q.ValidUntil = issue.AddDate(0, 0, seller.QuoteDays).Format("2006-01-02")
		}
		q.DueDate = q.ValidUntil
		if err := q.validate(); err != nil {
			return err
		}
		year := issue.Format("2006")
		n, err := nextNumber(tx, "quote:"+seller.QuoteNumberPrefix(year))
		if err != nil {
			return err
		}
		q.Number = seller.FormatQuoteNumber(year, n)
		q.Recalc()
		q.FinalizedAt = nowTS()
		pdf, err := render(q, seller)
		if err != nil {
			return err
		}
		snap, _ := json.Marshal(seller)
		q.SellerSnapshot, q.Status = string(snap), "open"
		if _, err := tx.Exec(`UPDATE quotes SET number=?, status='open', issue_date=?, valid_until=?, net_cents=?, tax_cents=?, gross_cents=?,
			seller_snapshot=?, pdf=?, issued_at=? WHERE id=?`,
			q.Number, q.IssueDate, q.ValidUntil, q.NetCents, q.TaxCents, q.GrossCents, q.SellerSnapshot, pdf, q.FinalizedAt, q.ID); err != nil {
			return err
		}
		out = q
		return nil
	})
	return out, err
}

// QuotePDF liefert das beim Ausstellen gespeicherte PDF.
func (s *Store) QuotePDF(id int64) ([]byte, error) {
	var pdf []byte
	err := s.db.QueryRow("SELECT pdf FROM quotes WHERE id = ? AND issued_at IS NOT NULL", id).Scan(&pdf)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return pdf, err
}

// SetQuoteStatus vermerkt die Entscheidung des Kunden: accepted, declined oder wieder open.
func (s *Store) SetQuoteStatus(id int64, status string) error {
	if status != "open" && status != "accepted" && status != "declined" {
		return invalidf("Unbekannter Status.")
	}
	decided := any(nowTS())
	if status == "open" {
		decided = nil
	}
	res, err := s.db.Exec(`UPDATE quotes SET status = ?, decided_at = ? WHERE id = ? AND issued_at IS NOT NULL AND status IN ('open','accepted','declined')`,
		status, decided, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return invalidf("Der Status lässt sich nur bei ausgestellten, noch nicht berechneten Angeboten ändern.")
	}
	return nil
}

func (s *Store) MarkQuoteSent(id int64) error {
	_, err := s.db.Exec("UPDATE quotes SET sent_at = ? WHERE id = ?", nowTS(), id)
	return err
}

// QuoteToInvoice legt aus einem ausgestellten Angebot einen Rechnungsentwurf an (Kunde, Betreff, Positionen,
// Preisart und Kategorie; Einleitung und Schluss aus den Rechnungsvorlagen) und markiert das Angebot als
// berechnet. Der Entwurf kann vor dem Festschreiben angepasst werden (z. B. Leistungsdatum, Mengen).
func (s *Store) QuoteToInvoice(id int64) (*Invoice, error) {
	var out *Invoice
	err := s.withTx(func(tx *sql.Tx) error {
		q, err := getQuote(tx, id)
		if err != nil {
			return err
		}
		switch {
		case q.FinalizedAt == "":
			return invalidf("Das Angebot ist noch ein Entwurf.")
		case q.Status == "invoiced":
			return invalidf("Aus diesem Angebot gibt es schon eine Rechnung.")
		case q.Status == "declined":
			return invalidf("Das Angebot wurde abgelehnt.")
		}
		set, err := loadSettings(tx)
		if err != nil {
			return err
		}
		inv := &Invoice{Kind: "invoice", Source: "manual", Currency: "EUR", CustomerID: q.CustomerID,
			CustNumber: q.CustNumber, CustName: q.CustName, CustContact: q.CustContact, CustStreet: q.CustStreet, CustZip: q.CustZip,
			CustCity: q.CustCity, CustCountry: q.CustCountry, CustEmail: q.CustEmail, CustVatID: q.CustVatID, CustBuyerRef: q.CustBuyerRef, CustFields: q.CustFields,
			ServiceFrom: q.ServiceFrom, ServiceTo: q.ServiceTo, Subject: q.Subject, Category: q.Category,
			Intro: set.IntroText, Closing: set.ClosingText, SmallBusiness: set.SmallBusiness, PricesGross: q.PricesGross && !set.SmallBusiness, DiscountBP: q.DiscountBP}
		inv.ApplyTerms(TermsFor(nil, set))
		inv.TaxExemptCode, inv.TaxExemptNote = set.TaxExemptCode, set.TaxExemptNote
		// Kundendaten aktuell halten, falls der Kunde inzwischen umgezogen ist
		if q.CustomerID > 0 {
			if c, err := scanCustomer(tx.QueryRow("SELECT "+customerCols+" FROM customers WHERE id = ?", q.CustomerID)); err == nil {
				inv.ApplyCustomer(c)
				inv.ApplyTerms(TermsFor(c, set))
			}
		}
		for _, it := range q.Items {
			it.ID = 0
			inv.Items = append(inv.Items, it)
		}
		// Gibt es Abschlagsrechnungen zum Angebot, wird daraus die Schlussrechnung, die sie abzieht.
		deps, err := quoteDepositIDs(tx, q.ID)
		if err != nil {
			return err
		}
		if len(deps) > 0 {
			inv.DocType, inv.DepositIDs = "final", deps
			inv.Subject = strings.TrimSpace("Schlussrechnung " + q.Subject)
			if inv.DiscountBP != 0 {
				// Ein Rabatt auf die Gesamtsumme würde auch die Abzüge mindern: als Positionsrabatt übernehmen.
				for k := range inv.Items {
					if inv.Items[k].DiscountBP != 0 {
						return invalidf("Das Angebot hat Positionsrabatte und einen Rabatt auf die Gesamtsumme. Für die Schlussrechnung mit Abschlägen bitte eine Rechnung von Hand anlegen und den Rabatt je Position eintragen.")
					}
					inv.Items[k].DiscountBP = inv.DiscountBP
				}
				inv.DiscountBP = 0
			}
		}
		if err := insertInvoice(tx, inv); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE quotes SET status = 'invoiced', invoice_id = ?, decided_at = COALESCE(decided_at, ?) WHERE id = ?",
			inv.ID, nowTS(), q.ID); err != nil {
			return err
		}
		// Projekt des Angebots gilt auch für die Rechnung
		if _, err := tx.Exec(`INSERT INTO project_docs(kind, doc_id, project_id)
			SELECT 'invoice', ?, project_id FROM project_docs WHERE kind = 'quote' AND doc_id = ?`, inv.ID, q.ID); err != nil {
			return err
		}
		out = inv
		return nil
	})
	return out, err
}

// QuoteOf liefert das Angebot, aus dem eine Rechnung entstanden ist (nil, wenn keins).
func (s *Store) QuoteOf(invoiceID int64) (*Quote, error) {
	q, err := scanQuote(s.db.QueryRow("SELECT "+quoteCols+quoteFrom+"WHERE q.invoice_id = ?", invoiceID))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return q, err
}
