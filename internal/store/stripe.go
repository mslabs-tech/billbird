package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// StripeTx ist eine verarbeitete Bewegung des Stripe-Guthabens.
type StripeTx struct {
	ID          string
	Type        string
	Date        string
	AmountCents int64
	FeeCents    int64
	Currency    string
	SourceID    string
	Status      string // done | open | manual | skipped
	Note        string
	InvoiceID   int64
	InvoiceNo   string
	ReceiptID   int64
	ReceiptNo   string
	BankTxID    int64
	ProcessedAt string
}

const stripeCols = `t.id, t.type, t.tx_date, t.amount_cents, t.fee_cents, t.currency, t.source_id, t.status, t.note,
	COALESCE(t.invoice_id,0), COALESCE(i.number,''), COALESCE(t.receipt_id,0), COALESCE(r.number,''), COALESCE(t.bank_tx_id,0), t.processed_at`
const stripeFrom = ` FROM stripe_tx t LEFT JOIN invoices i ON i.id = t.invoice_id LEFT JOIN receipts r ON r.id = t.receipt_id `

func scanStripe(sc scanner) (*StripeTx, error) {
	t := &StripeTx{}
	err := sc.Scan(&t.ID, &t.Type, &t.Date, &t.AmountCents, &t.FeeCents, &t.Currency, &t.SourceID, &t.Status, &t.Note,
		&t.InvoiceID, &t.InvoiceNo, &t.ReceiptID, &t.ReceiptNo, &t.BankTxID, &t.ProcessedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (s *Store) StripeTx(id string) (*StripeTx, error) {
	return scanStripe(s.db.QueryRow("SELECT "+stripeCols+stripeFrom+"WHERE t.id = ?", id))
}

// StripeTxBySource findet die Bewegung zu einer Zahlung (ch_…) o. Ä.
func (s *Store) StripeTxBySource(sourceID, typ string) (*StripeTx, error) {
	return scanStripe(s.db.QueryRow("SELECT "+stripeCols+stripeFrom+"WHERE t.source_id = ? AND t.type = ? ORDER BY t.tx_date LIMIT 1", sourceID, typ))
}

// SaveStripeTx legt die Bewegung an oder aktualisiert Status und Verknüpfungen.
func (s *Store) SaveStripeTx(t *StripeTx) error {
	t.ProcessedAt = nowTS()
	_, err := s.db.Exec(`INSERT INTO stripe_tx(id, type, tx_date, amount_cents, fee_cents, currency, source_id, status, note, invoice_id, receipt_id, bank_tx_id, processed_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET status=excluded.status, note=excluded.note, invoice_id=excluded.invoice_id,
			receipt_id=excluded.receipt_id, bank_tx_id=excluded.bank_tx_id, processed_at=excluded.processed_at`,
		t.ID, t.Type, t.Date, t.AmountCents, t.FeeCents, t.Currency, t.SourceID, t.Status, t.Note,
		nullID(t.InvoiceID), nullID(t.ReceiptID), nullID(t.BankTxID), t.ProcessedAt)
	return err
}

// StripeTxs listet Bewegungen, neueste zuerst; status "" = alle.
func (s *Store) StripeTxs(status string, limit int) ([]StripeTx, error) {
	q := "SELECT " + stripeCols + stripeFrom
	var args []any
	if status != "" {
		q += "WHERE t.status = ? "
		args = append(args, status)
	}
	q += "ORDER BY t.tx_date DESC, t.id DESC"
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StripeTx
	for rows.Next() {
		t, err := scanStripe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// StripeFeeMonth summiert die Gebühren eines Monats (YYYY-MM) und liefert das
// letzte Datum. Grundlage des Gebührenbelegs – immer neu aus allen Bewegungen
// berechnet, damit nichts doppelt zählt.
func (s *Store) StripeFeeMonth(month string) (cents int64, last string, err error) {
	var d sql.NullString
	err = s.db.QueryRow(`SELECT COALESCE(SUM(fee_cents),0), MAX(tx_date) FROM stripe_tx WHERE substr(tx_date,1,7) = ? AND fee_cents <> 0 AND currency = 'eur'`, month).Scan(&cents, &d)
	return cents, d.String, err
}

// ReceiptByExternalNo findet einen Beleg einer Quelle (z. B. "stripe") über die externe Nummer.
func (s *Store) ReceiptByExternalNo(source, no string) (*Receipt, error) {
	var id int64
	err := s.db.QueryRow("SELECT id FROM receipts WHERE source = ? AND external_no = ? ORDER BY id LIMIT 1", source, no).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.Receipt(id)
}

// OpenStripePayouts: Auszahlungen ohne zugeordnete Bankbuchung.
func (s *Store) OpenStripePayouts() ([]StripeTx, error) { return s.StripeTxs("open", 0) }

// LinkStripePayout verknüpft eine Auszahlung mit der Bankbuchung (Geldtransit, keine Einnahme).
func (s *Store) LinkStripePayout(stripeID string, bankTxID int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE stripe_tx SET status='done', bank_tx_id=?, processed_at=? WHERE id=? AND status='open'", bankTxID, nowTS(), stripeID); err != nil {
			return err
		}
		var amount int64
		if err := tx.QueryRow("SELECT amount_cents FROM stripe_tx WHERE id=?", stripeID).Scan(&amount); err != nil {
			return err
		}
		note := "Stripe-Auszahlung " + stripeID + " (Geldtransit, keine Einnahme)"
		if amount > 0 { // Stripe zieht ein negatives Guthaben vom Konto ein
			note = "Stripe-Abbuchung " + stripeID + " (Ausgleich des Stripe-Guthabens, Geldtransit, keine Ausgabe)"
		}
		_, err := tx.Exec("UPDATE bank_transactions SET status='matched', note=?, invoice_id=NULL, receipt_id=NULL, rule_id=NULL WHERE id=?",
			note, bankTxID)
		return err
	})
}

// UnlinkStripePayout löst die Zuordnung einer Bankbuchung zu einer Auszahlung.
func (s *Store) UnlinkStripePayout(bankTxID int64) error {
	_, err := s.db.Exec("UPDATE stripe_tx SET status='open', bank_tx_id=NULL WHERE bank_tx_id=?", bankTxID)
	return err
}

type StripeState struct{ LastSyncAt, LastError, LastWebhookAt, LastWebhookType string }

func (s *Store) StripeState() (StripeState, error) {
	var st StripeState
	err := s.db.QueryRow("SELECT last_sync_at, last_error, last_webhook_at, last_webhook_type FROM stripe_state WHERE id = 1").
		Scan(&st.LastSyncAt, &st.LastError, &st.LastWebhookAt, &st.LastWebhookType)
	return st, err
}

// StripeWebhookSeen vermerkt die letzte gültige Benachrichtigung (zur Kontrolle der Einrichtung).
func (s *Store) StripeWebhookSeen(eventType string) error {
	if len(eventType) > 100 {
		eventType = eventType[:100]
	}
	_, err := s.db.Exec("UPDATE stripe_state SET last_webhook_at=?, last_webhook_type=? WHERE id = 1", time.Now().UTC().Format(time.RFC3339), eventType)
	return err
}

func (s *Store) SetStripeState(st StripeState) error {
	_, err := s.db.Exec("UPDATE stripe_state SET last_sync_at=?, last_error=? WHERE id = 1", st.LastSyncAt, strings.TrimSpace(st.LastError))
	return err
}
