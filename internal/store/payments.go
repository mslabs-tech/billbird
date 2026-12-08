package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"billbird/internal/money"
)

// Zahlungen zu Rechnungen. Eine Rechnung kann in mehreren Teilen bezahlt werden;
// jede Zahlung zählt in der EÜR an ihrem Tag (§ 11 EStG). Sie wird beim Erfassen
// anteilig in Netto und Umsatzsteuer aufgeteilt – kumuliert gerundet, sodass alle
// Zahlungen zusammen exakt Netto und Steuer der Rechnung ergeben.
//
// Bei Stornorechnungen sind die Zahlungen Erstattungen (negativ). Zu erstatten ist,
// was auf die stornierte Rechnung tatsächlich gezahlt wurde.
//
// invoices.paid_at ist der Tag, an dem die Rechnung vollständig bezahlt war
// (Status „paid“); bei Teilzahlung bleibt sie „open“.

type Payment struct {
	ID          int64
	InvoiceID   int64
	PaidOn      string
	AmountCents int64 // brutto; Erstattungen negativ
	NetCents    int64
	TaxCents    int64
	BankTxID    int64
	Source      string // manual | bank | stripe | api | migration
	Note        string
	CreatedAt   string
}

// PaymentSources für Payment.Source.
var paymentSources = map[string]bool{"manual": true, "bank": true, "stripe": true, "api": true, "rule": true}

// openSQL: noch offener Betrag einer festgeschriebenen Rechnung bzw. Erstattung (Alias i).
const paidSQL = `COALESCE((SELECT SUM(p.amount_cents) FROM invoice_payments p WHERE p.invoice_id = i.id), 0)`
const cancelsPaidSQL = `COALESCE((SELECT SUM(p.amount_cents) FROM invoice_payments p WHERE p.invoice_id = i.cancels_id), 0)`

// Target ist der Betrag, der insgesamt fließen muss: bei Rechnungen der Bruttobetrag,
// bei Stornos die Erstattung dessen, was auf die stornierte Rechnung gezahlt wurde.
func (i *Invoice) Target() int64 {
	if i.Kind == "cancellation" {
		return -i.CancelsPaidCents
	}
	return i.GrossCents
}

// OpenCents ist der noch offene Betrag (0 bei Entwürfen und erledigten Rechnungen).
func (i *Invoice) OpenCents() int64 {
	if i.IsDraft() || i.Status != "open" {
		return 0
	}
	return i.Target() - i.PaidCents
}

// PartlyPaid: offene Rechnung, auf die schon etwas gezahlt wurde.
func (i *Invoice) PartlyPaid() bool { return i.Status == "open" && i.PaidCents != 0 }

// splitPayment teilt eine Zahlung in Netto und Steuer. Grundlage ist das Verhältnis
// target zu targetTax; gerundet wird kumuliert (bisher gezahlt + diese Zahlung), damit die
// letzte Zahlung Rundungsreste ausgleicht. Ganzzahlig ohne Überlauf über big-Arithmetik.
func splitPayment(before, amount, target, targetTax int64) (net, tax int64) {
	cum := func(x int64) int64 {
		if x == target {
			return targetTax
		}
		return money.MulDiv(x, targetTax, target)
	}
	tax = cum(before+amount) - cum(before)
	return amount - tax, tax
}

type paymentState struct {
	inv       *Invoice
	target    int64
	targetTax int64
	paid      int64
	lastOrig  string // letzte Zahlung auf die stornierte Rechnung (für Erstattungen)
}

func loadPaymentState(tx *sql.Tx, id int64) (*paymentState, error) {
	inv, err := getInvoice(tx, id)
	if err != nil {
		return nil, err
	}
	ps := &paymentState{inv: inv, target: inv.Target(), targetTax: inv.TaxCents, paid: inv.PaidCents}
	if inv.Kind == "cancellation" {
		var tax sql.NullInt64
		var last sql.NullString
		if err := tx.QueryRow("SELECT SUM(tax_cents), MAX(paid_on) FROM invoice_payments WHERE invoice_id = ?", inv.CancelsID).Scan(&tax, &last); err != nil {
			return nil, err
		}
		ps.targetTax, ps.lastOrig = -tax.Int64, last.String
	}
	return ps, nil
}

// AddPayment erfasst eine (Teil-)Zahlung bzw. Erstattung. Ist danach alles bezahlt,
// wird die Rechnung „bezahlt“ mit diesem Tag.
func (s *Store) AddPayment(invoiceID int64, date string, amount, bankTxID int64, source, note string) (*Payment, error) {
	var out *Payment
	err := s.withTx(func(tx *sql.Tx) error {
		var err error
		out, err = addPaymentTx(tx, invoiceID, date, amount, bankTxID, source, note)
		return err
	})
	return out, err
}

func addPaymentTx(tx *sql.Tx, invoiceID int64, date string, amount, bankTxID int64, source, note string) (*Payment, error) {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return nil, invalidf("Zahlungsdatum ungültig: %s", date)
	}
	if !paymentSources[source] {
		return nil, invalidf("unbekannte Zahlungsquelle")
	}
	ps, err := loadPaymentState(tx, invoiceID)
	if err != nil {
		return nil, err
	}
	inv := ps.inv
	if inv.IsDraft() || (inv.Kind != "invoice" && inv.Kind != "cancellation") {
		return nil, invalidf("Zahlungen gibt es nur zu festgeschriebenen Rechnungen")
	}
	if inv.Status != "open" {
		return nil, invalidf("die Rechnung ist nicht offen (%s)", inv.Status)
	}
	if inv.Kind == "cancellation" {
		if ps.target == 0 {
			return nil, invalidf("die stornierte Rechnung war nicht bezahlt – es gibt nichts zu erstatten")
		}
		if date < ps.lastOrig {
			return nil, invalidf("die Erstattung kann nicht vor dem Zahlungseingang (%s) liegen", germanDate(ps.lastOrig))
		}
	}
	open := ps.target - ps.paid
	switch {
	case amount == 0:
		return nil, invalidf("der Betrag darf nicht 0 sein")
	case (amount > 0) != (open > 0):
		if inv.Kind == "cancellation" {
			return nil, invalidf("Erstattungen werden mit negativem Betrag erfasst")
		}
		return nil, invalidf("der Betrag muss positiv sein")
	case abs64(amount) > abs64(open):
		return nil, invalidf("der Betrag (%s) ist höher als der offene Betrag (%s)", money.EUR(amount), money.EUR(open))
	}
	net, taxPart := splitPayment(ps.paid, amount, ps.target, ps.targetTax)
	p := &Payment{InvoiceID: invoiceID, PaidOn: date, AmountCents: amount, NetCents: net, TaxCents: taxPart,
		BankTxID: bankTxID, Source: source, Note: note, CreatedAt: nowTS()}
	res, err := tx.Exec(`INSERT INTO invoice_payments(invoice_id, paid_on, amount_cents, net_cents, tax_cents, bank_tx_id, source, note, created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, p.InvoiceID, p.PaidOn, p.AmountCents, p.NetCents, p.TaxCents, nullID(p.BankTxID), p.Source, p.Note, p.CreatedAt)
	if err != nil {
		return nil, err
	}
	p.ID, _ = res.LastInsertId()
	if amount == open {
		// vollständig bezahlt: Tag der letzten Zahlung; abweichendes EÜR-Jahr gilt nur für das bisherige Datum
		if _, err := tx.Exec("UPDATE invoices SET status = 'paid', paid_at = ?, eur_year = '' WHERE id = ?", date, invoiceID); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// Payments liefert die Zahlungen einer Rechnung (älteste zuerst).
func (s *Store) Payments(invoiceID int64) ([]Payment, error) {
	rows, err := s.db.Query(`SELECT id, invoice_id, paid_on, amount_cents, net_cents, tax_cents, COALESCE(bank_tx_id,0), source, note, created_at
		FROM invoice_payments WHERE invoice_id = ? ORDER BY paid_on, id`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payment
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ID, &p.InvoiceID, &p.PaidOn, &p.AmountCents, &p.NetCents, &p.TaxCents, &p.BankTxID, &p.Source, &p.Note, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePayment nimmt eine Zahlung zurück. Die Rechnung ist danach wieder offen;
// eine zugeordnete Bankbuchung wird wieder „neu“. Bei stornierten Rechnungen geht das
// nicht mehr, weil die Stornorechnung genau das Gezahlte erstattet.
func (s *Store) DeletePayment(paymentID int64) (invoiceID int64, err error) {
	err = s.withTx(func(tx *sql.Tx) error {
		var bankTx sql.NullInt64
		if err := tx.QueryRow("SELECT invoice_id, bank_tx_id FROM invoice_payments WHERE id = ?", paymentID).Scan(&invoiceID, &bankTx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		return deletePaymentsTx(tx, invoiceID, "id = ?", paymentID)
	})
	return invoiceID, err
}

// deletePaymentsTx löscht Zahlungen einer Rechnung (Bedingung cond mit args) und
// setzt Rechnung und Bankbuchungen zurück.
func deletePaymentsTx(tx *sql.Tx, invoiceID int64, cond string, args ...any) error {
	var status, kind string
	if err := tx.QueryRow("SELECT status, kind FROM invoices WHERE id = ?", invoiceID).Scan(&status, &kind); err != nil {
		return err
	}
	if status == "cancelled" {
		// Die Stornorechnung erstattet genau das Gezahlte – das darf sich danach nicht mehr ändern.
		return invalidf("die Rechnung ist storniert – ihre Zahlungen lassen sich nicht mehr ändern")
	}
	q := "SELECT id, COALESCE(bank_tx_id,0) FROM invoice_payments WHERE invoice_id = ? AND " + cond
	rows, err := tx.Query(q, append([]any{invoiceID}, args...)...)
	if err != nil {
		return err
	}
	var ids, txs []int64
	for rows.Next() {
		var id, b int64
		if err := rows.Scan(&id, &b); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
		if b > 0 {
			txs = append(txs, b)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		if _, err := tx.Exec("DELETE FROM invoice_payments WHERE id = ?", id); err != nil {
			return err
		}
	}
	for _, b := range txs {
		if _, err := tx.Exec("UPDATE bank_transactions SET status = 'new', invoice_id = NULL WHERE id = ? AND invoice_id = ?", b, invoiceID); err != nil {
			return err
		}
	}
	if status == "paid" {
		// ein Skontoabzug hing an den Zahlungen: mit der Rechnung wieder öffnen
		if _, err := tx.Exec("DELETE FROM invoice_deductions WHERE invoice_id = ?", invoiceID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE invoices SET status = 'open', paid_at = NULL, eur_year = '' WHERE id = ?", invoiceID); err != nil {
			return err
		}
	}
	return nil
}

// DeletePaymentsForTx nimmt die Zahlungen zurück, die aus einer Bankbuchung stammen.
func (s *Store) DeletePaymentsForTx(txID int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT DISTINCT invoice_id FROM invoice_payments WHERE bank_tx_id = ?", txID)
		if err != nil {
			return err
		}
		var invs []int64
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			invs = append(invs, id)
		}
		rows.Close()
		for _, id := range invs {
			if err := deletePaymentsTx(tx, id, "bank_tx_id = ?", txID); err != nil {
				return err
			}
		}
		return nil
	})
}

// paymentLabel für Anzeige der Quelle.
func PaymentSourceLabel(src string) string {
	switch src {
	case "bank", "rule":
		return "Bank"
	case "stripe":
		return "Stripe"
	case "api":
		return "API"
	case "migration":
		return "übernommen"
	}
	return "von Hand"
}

func (p Payment) String() string {
	return fmt.Sprintf("%s am %s", money.EUR(p.AmountCents), germanDate(p.PaidOn))
}
