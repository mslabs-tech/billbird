package store

import (
	"database/sql"
	"errors"
	"time"
)

// Forderungsausfall: Zahlt ein Kunde endgültig nicht (Insolvenz, erfolglose Vollstreckung, Verjährung …), wird der
// offene Rest ausgebucht. Wie Skonto ist das ein Abzug ohne Zahlung (Tabelle invoice_deductions, kind 'bad_debt'):
// Die EÜR rechnet nach Zufluss (§ 11 EStG), der nie geflossene Betrag war nie Einnahme und wird auch keine Ausgabe.
// Der Abzug wird wie eine Zahlung anteilig in Netto und Umsatzsteuer geteilt – das ist die Berichtigung von Entgelt
// und Umsatzsteuer nach § 17 Abs. 2 Nr. 1 UStG (wichtig bei Soll-Versteuerung). Die Rechnung ist danach erledigt
// (Status „paid“ mit dem Tag der Ausbuchung, erkennbar an WrittenOffCents) und wird nicht mehr gemahnt.
// Zahlt der Kunde später doch, wird die Ausbuchung zurückgenommen und die Zahlung normal erfasst.

// WrittenOff: die Rechnung wurde (teilweise) als Forderungsausfall ausgebucht.
func (i *Invoice) WrittenOff() bool { return i.WrittenOffCents != 0 }

// CanWriteOff: festgeschriebene, offene Rechnung mit offenem Rest.
func (i *Invoice) CanWriteOff() bool {
	return !i.IsDraft() && i.Kind == "invoice" && i.Status == "open" && i.OpenCents() > 0
}

// WriteOff bucht den offenen Rest einer Rechnung zum Tag date als Forderungsausfall aus.
func (s *Store) WriteOff(invoiceID int64, date, note string) (*Deduction, error) {
	var out *Deduction
	err := s.withTx(func(tx *sql.Tx) error {
		var err error
		out, err = writeOffTx(tx, invoiceID, date, note)
		return err
	})
	return out, err
}

func writeOffTx(tx *sql.Tx, invoiceID int64, date, note string) (*Deduction, error) {
	if _, err := time.ParseInLocation("2006-01-02", date, Loc); err != nil {
		return nil, invalidf("Datum der Ausbuchung ungültig")
	}
	if date > Today() {
		return nil, invalidf("die Ausbuchung kann nicht in der Zukunft liegen")
	}
	if len([]rune(note)) > 500 {
		return nil, invalidf("der Grund ist zu lang (höchstens 500 Zeichen)")
	}
	ps, err := loadPaymentState(tx, invoiceID)
	if err != nil {
		return nil, err
	}
	inv := ps.inv
	switch {
	case inv.IsDraft() || inv.Kind != "invoice":
		return nil, invalidf("ausbuchen lassen sich nur festgeschriebene Rechnungen")
	case inv.Status != "open":
		return nil, invalidf("die Rechnung ist nicht offen")
	case ps.target-ps.paid <= 0:
		return nil, invalidf("auf die Rechnung ist nichts mehr offen")
	case date < inv.IssueDate:
		return nil, invalidf("die Ausbuchung kann nicht vor dem Rechnungsdatum (%s) liegen", germanDate(inv.IssueDate))
	}
	var last sql.NullString
	if err := tx.QueryRow("SELECT MAX(paid_on) FROM invoice_payments WHERE invoice_id = ?", invoiceID).Scan(&last); err != nil {
		return nil, err
	}
	if last.Valid && date < last.String {
		return nil, invalidf("die Ausbuchung kann nicht vor der letzten Zahlung (%s) liegen", germanDate(last.String))
	}
	rest := ps.target - ps.paid
	net, taxPart := splitPayment(ps.paid, rest, ps.target, ps.targetTax)
	d := &Deduction{InvoiceID: invoiceID, Kind: "bad_debt", OnDate: date, AmountCents: rest, NetCents: net, TaxCents: taxPart,
		Note: note, CreatedAt: nowTS()}
	res, err := tx.Exec(`INSERT INTO invoice_deductions(invoice_id, kind, on_date, amount_cents, net_cents, tax_cents, note, created_at)
		VALUES(?,?,?,?,?,?,?,?)`, d.InvoiceID, d.Kind, d.OnDate, d.AmountCents, d.NetCents, d.TaxCents, d.Note, d.CreatedAt)
	if err != nil {
		return nil, err
	}
	d.ID, _ = res.LastInsertId()
	if _, err := tx.Exec("UPDATE invoices SET status = 'paid', paid_at = ?, eur_year = '' WHERE id = ?", date, invoiceID); err != nil {
		return nil, err
	}
	return d, nil
}

// RemoveWriteOff nimmt eine Ausbuchung zurück; die Rechnung ist wieder offen (Rest wie vorher).
func (s *Store) RemoveWriteOff(invoiceID int64) error {
	return s.removeDeduction(invoiceID, "bad_debt", "bei dieser Rechnung wurde nichts als Forderungsausfall ausgebucht")
}

func (s *Store) removeDeduction(invoiceID int64, kind, missing string) error {
	return s.withTx(func(tx *sql.Tx) error {
		var status string
		if err := tx.QueryRow("SELECT status FROM invoices WHERE id = ?", invoiceID).Scan(&status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if status != "paid" {
			return invalidf("nur bei erledigten Rechnungen möglich (die Rechnung ist %s)", status)
		}
		res, err := tx.Exec("DELETE FROM invoice_deductions WHERE invoice_id = ? AND kind = ?", invoiceID, kind)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return invalidf("%s", missing)
		}
		_, err = tx.Exec("UPDATE invoices SET status = 'open', paid_at = NULL, eur_year = '' WHERE id = ?", invoiceID)
		return err
	})
}
