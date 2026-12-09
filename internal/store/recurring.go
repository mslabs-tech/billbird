package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Recurring ist eine Vorlage für regelmäßig wiederkehrende Rechnungen.
type Recurring struct {
	ID             int64
	Name           string
	Active         bool
	CustomerID     int64
	CustomerName   string
	IntervalMonths int
	NextDate       string // nächstes Rechnungsdatum
	EndDate        string // optional: letzte Rechnung spätestens an diesem Tag
	Period         string // current | previous | none: welcher Leistungszeitraum abgerechnet wird
	Subject        string
	Intro          string
	Closing        string
	Items          []Item
	AutoFinalize   bool
	AutoSend       bool
	LastRun        string
	LastError      string
	Category       string // Kategorie der erzeugten Rechnungen ("" = Standard)
	DiscountBP     int64  // Rabatt auf die Gesamtsumme in Basispunkten
}

func (r *Recurring) Validate() error {
	if strings.TrimSpace(r.Name) == "" || r.CustomerID == 0 {
		return errors.New("Name und Kunde sind Pflicht")
	}
	if r.IntervalMonths < 1 || r.IntervalMonths > 36 {
		return errors.New("Intervall muss zwischen 1 und 36 Monaten liegen")
	}
	d, err := time.Parse("2006-01-02", r.NextDate)
	if err != nil {
		return errors.New("nächstes Rechnungsdatum fehlt")
	}
	if d.Day() > 28 {
		return errors.New("bitte einen Tag zwischen 1 und 28 wählen, damit jeder Monat ihn hat")
	}
	if r.EndDate != "" {
		if _, err := time.Parse("2006-01-02", r.EndDate); err != nil {
			return errors.New("Enddatum ungültig")
		}
	}
	if len(r.Items) == 0 {
		return errors.New("mindestens eine Position angeben")
	}
	if r.DiscountBP < 0 || r.DiscountBP > 10000 {
		return errors.New("der Rabatt muss zwischen 0 und 100 % liegen")
	}
	for k, it := range r.Items {
		if it.DiscountBP < 0 || it.DiscountBP > 10000 {
			return fmt.Errorf("Position %d: Rabatt muss zwischen 0 und 100 %% liegen", k+1)
		}
	}
	// dieselben Regeln wie für die Rechnung selbst (Menge ≠ 0, Grenzen, kein negativer Betrag) – sonst fiele
	// der Fehler erst beim Lauf auf und die Rechnung bliebe aus
	if err := (&Invoice{Items: r.Items, DiscountBP: r.DiscountBP}).Validate(); err != nil {
		return err
	}
	if r.AutoSend && !r.AutoFinalize {
		return errors.New("automatischer Versand setzt automatisches Festschreiben voraus")
	}
	return nil
}

// ServicePeriod liefert den Leistungszeitraum für ein Rechnungsdatum.
func (r *Recurring) ServicePeriod(issue time.Time) (from, to time.Time, ok bool) {
	start := time.Date(issue.Year(), issue.Month(), 1, 0, 0, 0, 0, issue.Location())
	switch r.Period {
	case "current":
	case "previous":
		start = start.AddDate(0, -r.IntervalMonths, 0)
	default:
		return time.Time{}, time.Time{}, false
	}
	return start, start.AddDate(0, r.IntervalMonths, -1), true
}

const recurringCols = `r.id, r.name, r.active, r.customer_id, c.name, r.interval_months, r.next_date, r.end_date, r.period,
	r.subject, r.intro, r.closing, r.items, r.auto_finalize, r.auto_send, r.last_run, r.last_error, r.category, r.discount_bp`

func scanRecurring(sc scanner) (*Recurring, error) {
	r := &Recurring{}
	var items string
	err := sc.Scan(&r.ID, &r.Name, &r.Active, &r.CustomerID, &r.CustomerName, &r.IntervalMonths, &r.NextDate, &r.EndDate, &r.Period,
		&r.Subject, &r.Intro, &r.Closing, &items, &r.AutoFinalize, &r.AutoSend, &r.LastRun, &r.LastError, &r.Category, &r.DiscountBP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return r, json.Unmarshal([]byte(items), &r.Items)
}

func (s *Store) RecurringList() ([]Recurring, error) {
	rows, err := s.db.Query("SELECT " + recurringCols + " FROM recurring r JOIN customers c ON c.id = r.customer_id ORDER BY r.active DESC, r.next_date")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recurring
	for rows.Next() {
		r, err := scanRecurring(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) Recurring(id int64) (*Recurring, error) {
	return scanRecurring(s.db.QueryRow("SELECT "+recurringCols+" FROM recurring r JOIN customers c ON c.id = r.customer_id WHERE r.id = ?", id))
}

func (s *Store) SaveRecurring(r *Recurring) error {
	if err := r.Validate(); err != nil {
		return err
	}
	for k := range r.Items {
		r.Items[k].ID, r.Items[k].Pos = 0, k+1
	}
	items, err := json.Marshal(r.Items)
	if err != nil {
		return err
	}
	if r.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO recurring(name, active, customer_id, interval_months, next_date, end_date, period, subject, intro, closing,
			items, auto_finalize, auto_send, category, discount_bp, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.Name, r.Active, r.CustomerID, r.IntervalMonths, r.NextDate, r.EndDate, r.Period, r.Subject, r.Intro, r.Closing,
			string(items), r.AutoFinalize, r.AutoSend, r.Category, r.DiscountBP, nowTS())
		if err != nil {
			return err
		}
		r.ID, err = res.LastInsertId()
		return err
	}
	_, err = s.db.Exec(`UPDATE recurring SET name=?, active=?, customer_id=?, interval_months=?, next_date=?, end_date=?, period=?, subject=?,
		intro=?, closing=?, items=?, auto_finalize=?, auto_send=?, category=?, discount_bp=? WHERE id=?`,
		r.Name, r.Active, r.CustomerID, r.IntervalMonths, r.NextDate, r.EndDate, r.Period, r.Subject, r.Intro, r.Closing,
		string(items), r.AutoFinalize, r.AutoSend, r.Category, r.DiscountBP, r.ID)
	return err
}

func (s *Store) DeleteRecurring(id int64) error {
	_, err := s.db.Exec("DELETE FROM recurring WHERE id = ?", id)
	return err
}

// AdvanceRecurring setzt das nächste Datum und vermerkt das Ergebnis des Laufs.
func (s *Store) AdvanceRecurring(id int64, next string, active bool, lastErr string) error {
	_, err := s.db.Exec("UPDATE recurring SET next_date=?, active=?, last_run=?, last_error=? WHERE id=?", next, active, nowTS(), lastErr, id)
	return err
}

func (s *Store) SetRecurringError(id int64, msg string) error {
	_, err := s.db.Exec("UPDATE recurring SET last_run=?, last_error=? WHERE id=?", nowTS(), msg, id)
	return err
}

// InvoiceForPeriod findet eine schon erzeugte Rechnung zu einer Vorlage und Periode.
func (s *Store) InvoiceForPeriod(recurringID int64, period string) (int64, error) {
	var id int64
	err := s.db.QueryRow("SELECT id FROM invoices WHERE recurring_id = ? AND recurring_period = ?", recurringID, period).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// ---------- Bankverbindungen (automatischer Abruf) ----------

type BankConnection struct {
	ID           int64
	Provider     string
	AspspName    string
	AspspCountry string
	State        string
	SessionID    string
	AccountUID   string
	IBAN         string
	AccountName  string
	Status       string // pending | active | expired | error | removed
	ValidUntil   string
	LastSyncAt   string
	LastError    string
	CreatedAt    string
}

// ExpiresSoon: die Bankfreigabe läuft in weniger als 14 Tagen ab.
func (c *BankConnection) ExpiresSoon() bool {
	t, err := time.Parse(time.RFC3339, c.ValidUntil)
	return err == nil && c.Status == "active" && time.Until(t) < 14*24*time.Hour
}

func (c *BankConnection) Expired() bool {
	t, err := time.Parse(time.RFC3339, c.ValidUntil)
	return err == nil && time.Now().After(t)
}

const connCols = `id, provider, aspsp_name, aspsp_country, state, session_id, account_uid, iban, account_name, status, valid_until, last_sync_at, last_error, created_at`

func scanConn(sc scanner) (*BankConnection, error) {
	c := &BankConnection{}
	err := sc.Scan(&c.ID, &c.Provider, &c.AspspName, &c.AspspCountry, &c.State, &c.SessionID, &c.AccountUID, &c.IBAN, &c.AccountName,
		&c.Status, &c.ValidUntil, &c.LastSyncAt, &c.LastError, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

func (s *Store) BankConnections() ([]BankConnection, error) {
	rows, err := s.db.Query("SELECT " + connCols + " FROM bank_connections WHERE status <> 'removed' AND status <> 'pending' ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BankConnection
	for rows.Next() {
		c, err := scanConn(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) BankConnection(id int64) (*BankConnection, error) {
	return scanConn(s.db.QueryRow("SELECT "+connCols+" FROM bank_connections WHERE id = ?", id))
}

func (s *Store) PendingConnectionByState(state string) (*BankConnection, error) {
	return scanConn(s.db.QueryRow("SELECT "+connCols+" FROM bank_connections WHERE status = 'pending' AND state = ? AND created_at > ?",
		state, time.Now().UTC().Add(-30*time.Minute).Format(time.RFC3339)))
}

func (s *Store) CreatePendingConnection(aspsp, country, state string) error {
	_, err := s.db.Exec("INSERT INTO bank_connections(aspsp_name, aspsp_country, state, created_at) VALUES(?,?,?,?)", aspsp, country, state, nowTS())
	return err
}

func (s *Store) SaveConnection(c *BankConnection) error {
	if c.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO bank_connections(provider, aspsp_name, aspsp_country, state, session_id, account_uid, iban, account_name,
			status, valid_until, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			"enablebanking", c.AspspName, c.AspspCountry, "", c.SessionID, c.AccountUID, c.IBAN, c.AccountName, c.Status, c.ValidUntil, nowTS())
		if err != nil {
			return err
		}
		c.ID, err = res.LastInsertId()
		return err
	}
	_, err := s.db.Exec(`UPDATE bank_connections SET state='', session_id=?, account_uid=?, iban=?, account_name=?, status=?, valid_until=?,
		last_sync_at=?, last_error=? WHERE id=?`,
		c.SessionID, c.AccountUID, c.IBAN, c.AccountName, c.Status, c.ValidUntil, c.LastSyncAt, c.LastError, c.ID)
	return err
}

// RemoveConnectionsForIBAN ersetzt ältere Verbindungen desselben Kontos (Erneuerung der Freigabe).
func (s *Store) RemoveConnectionsForIBAN(iban string, keepID int64) error {
	_, err := s.db.Exec("UPDATE bank_connections SET status='removed' WHERE iban = ? AND iban <> '' AND id <> ?", iban, keepID)
	return err
}
