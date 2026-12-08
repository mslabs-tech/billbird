package store

import (
	"database/sql"
	"errors"
	"time"

	"billbird/internal/money"
)

// Skonto: Die Rechnung nennt „x % Skonto bei Zahlung innerhalb von n Tagen ab Rechnungsdatum“. Zahlt der Kunde
// rechtzeitig den gekürzten Betrag, wird der Rest als Skonto abgezogen (Tabelle invoice_deductions) und die
// Rechnung ist bezahlt. Der Abzug ist keine Einnahme: EÜR und Auswertungen sehen nur die Zahlung. Er wird wie
// eine Zahlung anteilig in Netto und Steuer geteilt – das ist die Minderung von Entgelt und Umsatzsteuer
// nach § 17 UStG.

// SkontoToleranceCents: so viel darf der Kunde mehr abziehen als berechnet (Rundung beim Kunden, z. B. wenn er
// je Steuersatz rechnet). Mehr wird nicht als Skonto gewertet.
const SkontoToleranceCents = 1

// HasSkonto: die Rechnung nennt eine Skontobedingung.
func (i *Invoice) HasSkonto() bool {
	return i.SkontoBP > 0 && i.SkontoDays > 0 && i.Kind != "cancellation" && i.Kind != "quote"
}

// SkontoDate ist der letzte Tag, an dem mit Skonto gezahlt werden darf ("" ohne Skonto oder ohne Datum).
func (i *Invoice) SkontoDate() string {
	if !i.HasSkonto() || i.IssueDate == "" {
		return ""
	}
	d, err := time.ParseInLocation("2006-01-02", i.IssueDate, Loc)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, i.SkontoDays).Format("2006-01-02")
}

// SkontoCents ist der Skontobetrag auf den Rechnungsbetrag (brutto), kaufmännisch gerundet.
func (i *Invoice) SkontoCents() int64 {
	if !i.HasSkonto() {
		return 0
	}
	return money.Discount(i.GrossCents, i.SkontoBP)
}

// SkontoPayCents ist der Zahlbetrag bei Abzug von Skonto.
func (i *Invoice) SkontoPayCents() int64 { return i.GrossCents - i.SkontoCents() }

// SkontoFits: der noch offene Rest einer teilweise bezahlten Rechnung passt als Skonto (nicht mehr als vereinbart).
func (i *Invoice) SkontoFits() bool {
	rest := i.OpenCents()
	return i.HasSkonto() && i.Kind == "invoice" && i.Status == "open" && i.PaidCents > 0 && rest > 0 &&
		rest <= i.SkontoCents()+SkontoToleranceCents
}

// SkontoInTime: die letzte Zahlung kam innerhalb der Skontofrist (Voraussetzung für die automatische Buchung).
func (i *Invoice) SkontoInTime(lastPayment string) bool {
	d := i.SkontoDate()
	return d != "" && lastPayment != "" && lastPayment <= d
}

// Deduction ist ein Abzug, der eine Rechnung ohne Zahlung schließt.
type Deduction struct {
	ID          int64
	InvoiceID   int64
	Kind        string
	OnDate      string
	AmountCents int64 // brutto
	NetCents    int64
	TaxCents    int64
	Note        string
	CreatedAt   string
}

// ApplySkonto bucht den Rest einer teilweise bezahlten Rechnung als Skonto ab; die Rechnung ist danach bezahlt,
// mit dem Tag der letzten Zahlung. Auch nach Ablauf der Frist möglich (Entscheidung des Nutzers); der Bankabgleich
// bucht automatisch nur innerhalb der Frist.
func (s *Store) ApplySkonto(invoiceID int64, note string) (*Deduction, error) {
	var out *Deduction
	err := s.withTx(func(tx *sql.Tx) error {
		var err error
		out, err = applySkontoTx(tx, invoiceID, note)
		return err
	})
	return out, err
}

func applySkontoTx(tx *sql.Tx, invoiceID int64, note string) (*Deduction, error) {
	ps, err := loadPaymentState(tx, invoiceID)
	if err != nil {
		return nil, err
	}
	inv := ps.inv
	switch {
	case inv.IsDraft() || inv.Kind != "invoice":
		return nil, invalidf("Skonto gibt es nur bei festgeschriebenen Rechnungen")
	case inv.Status != "open":
		return nil, invalidf("die Rechnung ist nicht offen")
	case !inv.HasSkonto():
		return nil, invalidf("die Rechnung nennt kein Skonto")
	case inv.PaidCents <= 0:
		return nil, invalidf("Skonto setzt eine Zahlung voraus – bitte zuerst den gezahlten Betrag erfassen")
	case !inv.SkontoFits():
		return nil, invalidf("der offene Rest (%s) ist höher als das vereinbarte Skonto (%s)", money.EUR(inv.OpenCents()), money.EUR(inv.SkontoCents()))
	}
	var last string
	if err := tx.QueryRow("SELECT MAX(paid_on) FROM invoice_payments WHERE invoice_id = ?", invoiceID).Scan(&last); err != nil {
		return nil, err
	}
	rest := ps.target - ps.paid
	net, taxPart := splitPayment(ps.paid, rest, ps.target, ps.targetTax)
	d := &Deduction{InvoiceID: invoiceID, Kind: "skonto", OnDate: last, AmountCents: rest, NetCents: net, TaxCents: taxPart,
		Note: note, CreatedAt: nowTS()}
	res, err := tx.Exec(`INSERT INTO invoice_deductions(invoice_id, kind, on_date, amount_cents, net_cents, tax_cents, note, created_at)
		VALUES(?,?,?,?,?,?,?,?)`, d.InvoiceID, d.Kind, d.OnDate, d.AmountCents, d.NetCents, d.TaxCents, d.Note, d.CreatedAt)
	if err != nil {
		return nil, err
	}
	d.ID, _ = res.LastInsertId()
	if _, err := tx.Exec("UPDATE invoices SET status = 'paid', paid_at = ?, eur_year = '' WHERE id = ?", last, invoiceID); err != nil {
		return nil, err
	}
	return d, nil
}

// Deduction liefert den Abzug einer Rechnung (ErrNotFound, wenn es keinen gibt).
func (s *Store) Deduction(invoiceID int64) (*Deduction, error) {
	d := &Deduction{}
	err := s.db.QueryRow(`SELECT id, invoice_id, kind, on_date, amount_cents, net_cents, tax_cents, note, created_at
		FROM invoice_deductions WHERE invoice_id = ?`, invoiceID).
		Scan(&d.ID, &d.InvoiceID, &d.Kind, &d.OnDate, &d.AmountCents, &d.NetCents, &d.TaxCents, &d.Note, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

// RemoveSkonto nimmt einen Skontoabzug zurück; die Rechnung ist wieder offen (Rest wie vorher).
func (s *Store) RemoveSkonto(invoiceID int64) error {
	return s.removeDeduction(invoiceID, "skonto", "bei dieser Rechnung wurde kein Skonto abgezogen")
}
