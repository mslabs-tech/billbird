package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"billbird/internal/bank"
)

type BankTx struct {
	ID           int64
	BookingDate  string
	ValueDate    string
	AmountCents  int64
	Currency     string
	Counterparty string
	IBAN         string
	Purpose      string
	Status       string // new | matched | ignored
	InvoiceID    int64
	InvoiceNo    string
	ReceiptID    int64
	ReceiptNo    string
	RuleID       int64
	Note         string
}

// ImportTransactions speichert neue Buchungen; schon vorhandene werden übersprungen.
// ImportTransactions übernimmt Buchungen ohne Doppelungen:
//
//  1. Ist der Schlüssel bekannt (gleiche Quelle, schon importiert), wird die
//     Buchung übersprungen.
//  2. Sonst wird eine vorhandene Buchung aus einer anderen Quelle gesucht, der
//     aus dieser Quelle noch keine Buchung zugeordnet ist: gleicher Betrag und
//     gleicher Tag, oder bis zu 3 Tage Abstand bei gleicher IBAN bzw. gleichem
//     Namen. Ihr wird der Schlüssel angehängt – so wird dieselbe Zahlung auch
//     bei späteren Importen aus beiden Quellen nie zweimal angelegt.
//  3. Erst dann entsteht eine neue Buchung.
func (s *Store) ImportTransactions(txs []bank.Transaction) (added, dup int, err error) {
	err = s.withTx(func(tx *sql.Tx) error {
		for _, t := range txs {
			if t.Key == "" {
				return errors.New("Buchung ohne Schlüssel")
			}
			src := bank.KeySource(t.Key)
			var known int
			if err := tx.QueryRow("SELECT COUNT(*) FROM bank_tx_keys WHERE key = ?", t.Key).Scan(&known); err != nil {
				return err
			}
			if known > 0 {
				dup++
				continue
			}
			match, err := findSameTx(tx, t, src)
			if err != nil {
				return err
			}
			if match > 0 {
				if _, err := tx.Exec("INSERT INTO bank_tx_keys(key, tx_id, source) VALUES(?,?,?)", t.Key, match, src); err != nil {
					return err
				}
				dup++
				continue
			}
			status := "new"
			if t.AmountCents == 0 {
				status = "ignored"
			}
			res, err := tx.Exec(`INSERT INTO bank_transactions(dedupe_key, booking_date, value_date, amount_cents, currency, counterparty, counterparty_iban, purpose, status, imported_at)
				VALUES(?,?,?,?,?,?,?,?,?,?)`,
				t.Key, t.BookingDate, t.ValueDate, t.AmountCents, t.Currency, t.Counterparty, t.IBAN, t.Purpose, status, nowTS())
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			if _, err := tx.Exec("INSERT INTO bank_tx_keys(key, tx_id, source) VALUES(?,?,?)", t.Key, id, src); err != nil {
				return err
			}
			added++
		}
		return nil
	})
	return
}

// findSameTx sucht dieselbe Zahlung aus einer anderen Quelle (siehe ImportTransactions).
func findSameTx(tx *sql.Tx, t bank.Transaction, src string) (int64, error) {
	rows, err := tx.Query(`SELECT t.id, t.booking_date, t.value_date, t.counterparty, t.counterparty_iban FROM bank_transactions t
		WHERE t.amount_cents = ? AND t.booking_date BETWEEN date(?, '-3 days') AND date(?, '+3 days')
		AND NOT EXISTS (SELECT 1 FROM bank_tx_keys k WHERE k.tx_id = t.id AND k.source = ?)
		ORDER BY t.id`,
		t.AmountCents, t.BookingDate, t.BookingDate, src)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	best, bestScore := int64(0), -1
	for rows.Next() {
		var id int64
		var bd, vd, name, iban string
		if err := rows.Scan(&id, &bd, &vd, &name, &iban); err != nil {
			return 0, err
		}
		sameDay := bd == t.BookingDate || (vd != "" && vd == t.BookingDate) || (t.ValueDate != "" && bd == t.ValueDate) ||
			(vd != "" && vd == t.ValueDate)
		sameIBAN := iban != "" && strings.EqualFold(iban, t.IBAN)
		sameName := similarName(name, t.Counterparty)
		if !sameDay && !sameIBAN && !sameName {
			continue // anderer Tag und nichts Gemeinsames: andere Zahlung
		}
		score := 0
		if sameDay {
			score += 4
		}
		if sameIBAN {
			score += 2
		}
		if sameName {
			score++
		}
		if score > bestScore {
			best, bestScore = id, score
		}
	}
	return best, rows.Err()
}

// similarName vergleicht Empfänger-/Auftraggebernamen großzügig (Banken kürzen
// und schreiben unterschiedlich).
func similarName(a, b string) bool {
	norm := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	a, b = norm(a), norm(b)
	if len(a) < 4 || len(b) < 4 {
		return false
	}
	ra, rb := []rune(a), []rune(b)
	return strings.Contains(a, b) || strings.Contains(b, a) || (len(ra) >= 8 && len(rb) >= 8 && string(ra[:8]) == string(rb[:8]))
}

const txCols = `t.id, t.booking_date, t.value_date, t.amount_cents, t.currency, t.counterparty, t.counterparty_iban, t.purpose, t.status,
	COALESCE(t.invoice_id,0), COALESCE(i.number, CASE WHEN t.invoice_id IS NOT NULL THEN 'Entwurf' END, ''), COALESCE(t.rule_id,0), t.note,
	COALESCE(t.receipt_id,0), COALESCE(r.number,'')`

const txFrom = ` FROM bank_transactions t LEFT JOIN invoices i ON i.id = t.invoice_id LEFT JOIN receipts r ON r.id = t.receipt_id `

func scanTx(r scanner) (*BankTx, error) {
	t := &BankTx{}
	err := r.Scan(&t.ID, &t.BookingDate, &t.ValueDate, &t.AmountCents, &t.Currency, &t.Counterparty, &t.IBAN, &t.Purpose, &t.Status,
		&t.InvoiceID, &t.InvoiceNo, &t.RuleID, &t.Note, &t.ReceiptID, &t.ReceiptNo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (s *Store) Transaction(id int64) (*BankTx, error) {
	return scanTx(s.db.QueryRow("SELECT "+txCols+txFrom+"WHERE t.id = ?", id))
}

type TxFilter struct {
	Status    string // "" = alle
	Direction string // "in", "out" oder ""
	InvoiceID int64
	ReceiptID int64
	Q         string // Auftraggeber/Empfänger, IBAN (Leerzeichen egal), Verwendungszweck, Notiz oder Betrag
	Year      string // Buchungsjahr JJJJ
	From, To  string // Buchungstag von/bis (JJJJ-MM-TT, jeweils einschließlich)
	Limit     int    // 0 = 500, < 0 = unbegrenzt
}

// where liefert die Bedingungen des Filters (ohne Sortierung und Grenze).
func (f TxFilter) where() (string, []any) {
	q := " WHERE 1=1"
	var args []any
	if f.Status != "" {
		q += " AND t.status = ?"
		args = append(args, f.Status)
	}
	switch f.Direction {
	case "in":
		q += " AND t.amount_cents > 0"
	case "out":
		q += " AND t.amount_cents < 0"
	}
	if f.InvoiceID > 0 {
		q += " AND t.invoice_id = ?"
		args = append(args, f.InvoiceID)
	}
	if f.ReceiptID > 0 {
		q += " AND t.receipt_id = ?"
		args = append(args, f.ReceiptID)
	}
	if f.Year != "" {
		q += " AND substr(t.booking_date, 1, 4) = ?"
		args = append(args, f.Year)
	}
	if f.From != "" {
		q += " AND t.booking_date >= ?"
		args = append(args, f.From)
	}
	if f.To != "" {
		q += " AND t.booking_date <= ?"
		args = append(args, f.To)
	}
	if text := strings.TrimSpace(f.Q); text != "" {
		cond, a := textMatch(text, "t.amount_cents", "t.counterparty", "t.purpose", "t.note")
		q += " AND (" + cond + ` OR replace(t.counterparty_iban, ' ', '') LIKE ? ESCAPE '\')`
		args = append(append(args, a...), likeArg(strings.ReplaceAll(text, " ", "")))
	}
	return q, args
}

// TxTotals sind Anzahl und Summen aller Buchungen zu einem Filter (ohne Grenze).
type TxTotals struct {
	Count    int
	InCents  int64 // Summe der Eingänge
	OutCents int64 // Summe der Abbuchungen (negativ)
}

// Net ist der Saldo der Treffer.
func (t TxTotals) Net() int64 { return t.InCents + t.OutCents }

func (s *Store) TxTotals(f TxFilter) (TxTotals, error) {
	var t TxTotals
	cond, args := f.where()
	err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN t.amount_cents > 0 THEN t.amount_cents END), 0),
		COALESCE(SUM(CASE WHEN t.amount_cents < 0 THEN t.amount_cents END), 0) FROM bank_transactions t`+cond, args...).
		Scan(&t.Count, &t.InCents, &t.OutCents)
	return t, err
}

// Transactions listet Buchungen; status "" = alle, invoiceID > 0 = nur zu dieser Rechnung.
func (s *Store) Transactions(status string, invoiceID int64, limit int) ([]BankTx, error) {
	return s.FindTransactions(TxFilter{Status: status, InvoiceID: invoiceID, Limit: limit})
}

func (s *Store) FindTransactions(f TxFilter) ([]BankTx, error) {
	cond, args := f.where()
	q := "SELECT " + txCols + txFrom + cond + " ORDER BY t.booking_date DESC, t.id DESC"
	switch {
	case f.Limit == 0:
		q += " LIMIT 500"
	case f.Limit > 0:
		q += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BankTx
	for rows.Next() {
		t, err := scanTx(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) LinkTransaction(txID, invoiceID, ruleID int64) error {
	_, err := s.db.Exec("UPDATE bank_transactions SET status='matched', invoice_id=?, rule_id=?, receipt_id=NULL WHERE id=?", invoiceID, nullID(ruleID), txID)
	return err
}

// LinkTransactionReceipt ordnet eine Buchung einem Beleg zu.
func (s *Store) LinkTransactionReceipt(txID, receiptID int64) error {
	_, err := s.db.Exec("UPDATE bank_transactions SET status='matched', receipt_id=?, invoice_id=NULL, rule_id=NULL WHERE id=?", receiptID, txID)
	return err
}

// SetTransactionStatus setzt new/ignored und löst eine Zuordnung.
func (s *Store) SetTransactionStatus(txID int64, status, note string) error {
	_, err := s.db.Exec("UPDATE bank_transactions SET status=?, note=?, invoice_id=NULL, rule_id=NULL, receipt_id=NULL WHERE id=?", status, note, txID)
	return err
}

// LatestBookingDate liefert das jüngste Buchungsdatum ("" ohne Buchungen).
func (s *Store) LatestBookingDate() (string, error) {
	var d sql.NullString
	err := s.db.QueryRow("SELECT MAX(booking_date) FROM bank_transactions").Scan(&d)
	return d.String, err
}

// ---------- Regeln: aus Zahlungseingängen automatisch Rechnungen erzeugen ----------

type Rule struct {
	ID                int64
	Name              string
	Active            bool
	MatchCounterparty string
	MatchIBAN         string
	MatchPurpose      string
	MinCents          int64
	MaxCents          int64
	CustomerID        int64
	CustomerName      string
	Description       string
	Unit              string
	RateBP            int64
	AutoFinalize      bool
	AutoSend          bool   // festgeschriebene Rechnung per E-Mail an den Kunden senden
	ServicePeriod     string // "" = Leistungsdatum ist der Buchungstag, "month" = Kalendermonat der Buchung
	ExpectMonths      int    // erwarteter Rhythmus in Monaten (0 = keine Erwartung)
	GraceDays         int    // Toleranz in Tagen, bevor eine Zahlung als ausgeblieben gilt
	Category          string // Kategorie der erzeugten Rechnung ("" = Standard)
}

// ServiceRange liefert den Leistungszeitraum für einen Zahlungseingang am Tag booking
// (JJJJ-MM-TT): ohne Einstellung nur den Buchungstag, bei "month" den ganzen Kalendermonat.
func (r *Rule) ServiceRange(booking string) (from, to string) {
	if r.ServicePeriod != "month" {
		return booking, ""
	}
	d, err := time.Parse("2006-01-02", booking)
	if err != nil {
		return booking, ""
	}
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	return first.Format("2006-01-02"), first.AddDate(0, 1, -1).Format("2006-01-02")
}

// Matches prüft, ob ein Zahlungseingang zur Regel passt. Leere Bedingungen
// gelten als erfüllt, mindestens eine Bedingung muss aber gesetzt sein.
func (r *Rule) Matches(t *BankTx) bool {
	if !r.Active || t.AmountCents <= 0 {
		return false
	}
	if r.MatchCounterparty == "" && r.MatchIBAN == "" && r.MatchPurpose == "" {
		return false
	}
	if r.MatchCounterparty != "" && !strings.Contains(strings.ToLower(t.Counterparty), strings.ToLower(r.MatchCounterparty)) {
		return false
	}
	if r.MatchIBAN != "" && !strings.EqualFold(strings.ReplaceAll(r.MatchIBAN, " ", ""), t.IBAN) {
		return false
	}
	if r.MatchPurpose != "" && !strings.Contains(strings.ToLower(t.Purpose), strings.ToLower(r.MatchPurpose)) {
		return false
	}
	if r.MinCents > 0 && t.AmountCents < r.MinCents {
		return false
	}
	if r.MaxCents > 0 && t.AmountCents > r.MaxCents {
		return false
	}
	return true
}

const ruleCols = `r.id, r.name, r.active, r.match_counterparty, r.match_iban, r.match_purpose, r.min_cents, r.max_cents,
	r.customer_id, c.name, r.description, r.unit, r.tax_rate_bp, r.auto_finalize, r.auto_send, r.service_period, r.expect_months, r.grace_days, r.category`

func scanRule(sc scanner) (*Rule, error) {
	r := &Rule{}
	err := sc.Scan(&r.ID, &r.Name, &r.Active, &r.MatchCounterparty, &r.MatchIBAN, &r.MatchPurpose, &r.MinCents, &r.MaxCents,
		&r.CustomerID, &r.CustomerName, &r.Description, &r.Unit, &r.RateBP, &r.AutoFinalize, &r.AutoSend, &r.ServicePeriod, &r.ExpectMonths, &r.GraceDays, &r.Category)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *Store) Rules() ([]Rule, error) {
	rows, err := s.db.Query("SELECT " + ruleCols + " FROM rules r JOIN customers c ON c.id = r.customer_id ORDER BY r.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) Rule(id int64) (*Rule, error) {
	return scanRule(s.db.QueryRow("SELECT "+ruleCols+" FROM rules r JOIN customers c ON c.id = r.customer_id WHERE r.id = ?", id))
}

func (s *Store) SaveRule(r *Rule) error {
	if r.Name == "" || r.CustomerID == 0 || r.Description == "" {
		return errors.New("Name, Kunde und Positionstext sind Pflicht")
	}
	if r.MatchCounterparty == "" && r.MatchIBAN == "" && r.MatchPurpose == "" {
		return errors.New("mindestens eine Bedingung (Auftraggeber, IBAN oder Verwendungszweck) angeben")
	}
	if r.ServicePeriod != "" && r.ServicePeriod != "month" {
		return errors.New("unbekannter Leistungszeitraum")
	}
	if r.AutoSend && !r.AutoFinalize {
		return errors.New("automatischer Versand setzt sofortiges Festschreiben voraus")
	}
	switch r.ExpectMonths {
	case 0, 1, 2, 3, 6, 12:
	default:
		return errors.New("erwarteter Rhythmus: monatlich, alle 2, 3 oder 6 Monate oder jährlich")
	}
	if r.GraceDays < 0 || r.GraceDays > 60 {
		return errors.New("Toleranz zwischen 0 und 60 Tagen angeben")
	}
	if r.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO rules(name, active, match_counterparty, match_iban, match_purpose, min_cents, max_cents, customer_id, description, unit, tax_rate_bp, auto_finalize, auto_send, service_period, expect_months, grace_days, category, created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, r.Name, r.Active, r.MatchCounterparty, r.MatchIBAN, r.MatchPurpose, r.MinCents, r.MaxCents,
			r.CustomerID, r.Description, r.Unit, r.RateBP, r.AutoFinalize, r.AutoSend, r.ServicePeriod, r.ExpectMonths, r.GraceDays, r.Category, nowTS())
		if err != nil {
			return err
		}
		r.ID, err = res.LastInsertId()
		return err
	}
	_, err := s.db.Exec(`UPDATE rules SET name=?, active=?, match_counterparty=?, match_iban=?, match_purpose=?, min_cents=?, max_cents=?,
		customer_id=?, description=?, unit=?, tax_rate_bp=?, auto_finalize=?, auto_send=?, service_period=?, expect_months=?, grace_days=?, category=? WHERE id=?`, r.Name, r.Active,
		r.MatchCounterparty, r.MatchIBAN, r.MatchPurpose, r.MinCents, r.MaxCents, r.CustomerID, r.Description, r.Unit, r.RateBP, r.AutoFinalize,
		r.AutoSend, r.ServicePeriod, r.ExpectMonths, r.GraceDays, r.Category, r.ID)
	return err
}

func (s *Store) DeleteRule(id int64) error {
	_, err := s.db.Exec("DELETE FROM rules WHERE id = ?", id)
	return err
}
