package store

import (
	"billbird/internal/textextract"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Position ist eine feste Zeile der Einnahmenüberschussrechnung (angelehnt an
// die Anlage EÜR). Eigene Kategorien (siehe categories.go) zeigen auf eine Position.
type Position struct {
	Key   string
	Label string
	Kind  string // expense | income
	// DeductiblePct: abziehbarer Anteil des Nettobetrags als Betriebsausgabe (Bewirtung 70 %).
	DeductiblePct int64
	// NoInputTax: Betrag enthält keine Vorsteuer (z. B. Zahlung an das Finanzamt, Gebühren).
	NoInputTax bool
	// Asset: Anlagegut, wird nicht sofort als Ausgabe gebucht (Abschreibung).
	Asset bool
	Hint  string
}

// PosRevenue ist die Position der Rechnungserlöse.
const PosRevenue = "erloese"

var Positions = []Position{
	{Key: PosRevenue, Label: "Umsatzerlöse (Rechnungen)", Kind: "income", DeductiblePct: 100},
	{Key: "einnahme_sonstige", Label: "Sonstige Betriebseinnahmen", Kind: "income", DeductiblePct: 100},
	{Key: "ust_erstattung", Label: "Vom Finanzamt erstattete Umsatzsteuer", Kind: "income", DeductiblePct: 100, NoInputTax: true},
	{Key: "fremdleistungen", Label: "Fremdleistungen, Subunternehmer", Kind: "expense", DeductiblePct: 100},
	{Key: "waren", Label: "Waren, Material", Kind: "expense", DeductiblePct: 100},
	{Key: "software", Label: "Software, IT, Hosting, Cloud", Kind: "expense", DeductiblePct: 100},
	{Key: "telekom", Label: "Telefon, Internet", Kind: "expense", DeductiblePct: 100},
	{Key: "buero", Label: "Bürobedarf, Porto", Kind: "expense", DeductiblePct: 100},
	{Key: "werbung", Label: "Werbekosten", Kind: "expense", DeductiblePct: 100},
	{Key: "raum", Label: "Raumkosten, Miete", Kind: "expense", DeductiblePct: 100},
	{Key: "miete_wg", Label: "Miete/Leasing für Geräte", Kind: "expense", DeductiblePct: 100},
	{Key: "gwg", Label: "Geringwertige Wirtschaftsgüter (bis 800 € netto)", Kind: "expense", DeductiblePct: 100},
	{Key: "anlage", Label: "Anlagegut über 800 € netto (Abschreibung)", Kind: "expense", DeductiblePct: 0, Asset: true,
		Hint: "Wird nicht sofort als Ausgabe gebucht, sondern über die Nutzungsdauer abgeschrieben (AfA). Vorsteuer ist sofort abziehbar."},
	{Key: "reise", Label: "Reisekosten (Fahrt, Übernachtung)", Kind: "expense", DeductiblePct: 100},
	{Key: "kfz", Label: "Kfz-Kosten", Kind: "expense", DeductiblePct: 100},
	{Key: "bewirtung", Label: "Bewirtung (70 % abziehbar)", Kind: "expense", DeductiblePct: 70,
		Hint: "Nur 70 % des Nettobetrags sind Betriebsausgabe, die Vorsteuer ist voll abziehbar."},
	{Key: "fortbildung", Label: "Fortbildung, Fachliteratur", Kind: "expense", DeductiblePct: 100},
	{Key: "beratung", Label: "Rechts- und Steuerberatung, Buchführung", Kind: "expense", DeductiblePct: 100},
	{Key: "versicherung", Label: "Versicherungen, Beiträge", Kind: "expense", DeductiblePct: 100},
	{Key: "gebuehren", Label: "Kontoführung, Zahlungsgebühren", Kind: "expense", DeductiblePct: 100},
	{Key: "personal", Label: "Personalkosten", Kind: "expense", DeductiblePct: 100},
	{Key: "sonstige", Label: "Sonstige Betriebsausgaben", Kind: "expense", DeductiblePct: 100},
	{Key: "ust_zahlung", Label: "An das Finanzamt gezahlte Umsatzsteuer", Kind: "expense", DeductiblePct: 100, NoInputTax: true},
}

func PositionByKey(key string) (Position, bool) {
	for _, c := range Positions {
		if c.Key == key {
			return c, true
		}
	}
	return Position{}, false
}

type Receipt struct {
	ID            int64
	Number        string
	Kind          string // expense | income
	Date          string
	Supplier      string
	SupplierID    int64 // Lieferant (nur Ausgaben), siehe suppliers.go
	SupplierVatID string
	// nur beim Speichern: IBAN des Lieferanten (E-Rechnung, Bankbuchung), ergänzt eine leere IBAN des Kontakts;
	// SupplierCreated meldet, dass dabei ein neuer Lieferant angelegt wurde
	SupplierIBAN    string
	SupplierCreated bool
	ExternalNo      string // Rechnungsnummer des Lieferanten
	Description     string
	Category        string
	NetCents        int64
	TaxCents        int64
	GrossCents      int64
	DueDate         string
	PaidAt          string
	EURYear         string // abweichendes EÜR-Jahr nach der 10-Tage-Regel, sonst leer
	PaymentMethod   string // bank | cash | private | ""
	Source          string // manual | bank | einvoice | rule
	Notes           string
	// Anlagegut (nur in Kategorien der Position „anlage“, siehe assets.go)
	AssetMethod    string // linear | pool
	AssetLifeYears int
	AcquiredOn     string // Anschaffung (Lieferung); leer = Belegdatum
	DisposedOn     string // Abgang (Verkauf, Entnahme)
	CreatedAt      string
	UpdatedAt      string
	FileCount      int
	Files          []ReceiptFile
	// Weiterberechnet mit dieser Rechnung (Entwurf oder festgeschrieben); 0 = nicht weiterberechnet
	RebillInvoiceID int64
	RebillNumber    string
}

type ReceiptFile struct {
	ID        int64
	ReceiptID int64
	Name      string
	Mime      string
	Size      int64
	SHA256    string
	CreatedAt string
}

func (r *Receipt) validate(c Category, ok bool) error {
	if !ok {
		return invalidf("bitte eine Kategorie wählen")
	}
	if c.Kind != r.Kind {
		return invalidf("Kategorie passt nicht zur Belegart")
	}
	if _, err := time.Parse("2006-01-02", r.Date); err != nil {
		return invalidf("Belegdatum fehlt oder ist ungültig")
	}
	if abs64(r.GrossCents) > MaxTotalCents || abs64(r.NetCents) > MaxTotalCents {
		return invalidf("Betrag außerhalb des zulässigen Bereichs")
	}
	if r.NetCents+r.TaxCents != r.GrossCents {
		return invalidf("Netto + Steuer ergibt nicht den Bruttobetrag")
	}
	if r.TaxCents != 0 && (r.TaxCents > 0) != (r.GrossCents > 0) {
		return invalidf("Steuer und Bruttobetrag müssen dasselbe Vorzeichen haben")
	}
	if abs64(r.TaxCents) > abs64(r.GrossCents) {
		return invalidf("die Steuer ist größer als der Bruttobetrag")
	}
	if err := CheckEURYear(r.PaidAt, r.EURYear); err != nil {
		return err
	}
	for _, d := range []struct{ name, v string }{{"Zahlungsdatum", r.PaidAt}, {"Fälligkeit", r.DueDate}} {
		if d.v != "" {
			if _, err := time.Parse("2006-01-02", d.v); err != nil {
				return invalidf("%s ungültig: %s", d.name, d.v)
			}
		}
	}
	if c.NoInputTax && r.TaxCents != 0 {
		return invalidf("in dieser Kategorie gibt es keine Vorsteuer")
	}
	return r.validateAsset(c.Asset)
}

const receiptCols = `r.id, r.number, r.kind, r.receipt_date, r.supplier, r.supplier_vat_id, r.external_no, r.description, r.category,
	r.net_cents, r.tax_cents, r.gross_cents, r.due_date, r.paid_at, r.payment_method, r.source, r.notes, r.created_at, r.updated_at,
	r.eur_year, r.asset_method, r.asset_life_years, r.acquired_on, r.disposed_on, (SELECT COUNT(*) FROM receipt_files f WHERE f.receipt_id = r.id),
	COALESCE(r.supplier_id, 0), COALESCE(r.rebill_invoice_id, 0), COALESCE((SELECT x.number FROM invoices x WHERE x.id = r.rebill_invoice_id), '')`

func scanReceipt(sc scanner) (*Receipt, error) {
	r := &Receipt{}
	err := sc.Scan(&r.ID, &r.Number, &r.Kind, &r.Date, &r.Supplier, &r.SupplierVatID, &r.ExternalNo, &r.Description, &r.Category,
		&r.NetCents, &r.TaxCents, &r.GrossCents, &r.DueDate, &r.PaidAt, &r.PaymentMethod, &r.Source, &r.Notes, &r.CreatedAt, &r.UpdatedAt, &r.EURYear,
		&r.AssetMethod, &r.AssetLifeYears, &r.AcquiredOn, &r.DisposedOn, &r.FileCount, &r.SupplierID, &r.RebillInvoiceID, &r.RebillNumber)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *Store) Receipt(id int64) (*Receipt, error) {
	r, err := scanReceipt(s.db.QueryRow("SELECT "+receiptCols+" FROM receipts r WHERE r.id = ?", id))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT id, receipt_id, name, mime, size, sha256, created_at FROM receipt_files WHERE receipt_id = ? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f ReceiptFile
		if err := rows.Scan(&f.ID, &f.ReceiptID, &f.Name, &f.Mime, &f.Size, &f.SHA256, &f.CreatedAt); err != nil {
			return nil, err
		}
		r.Files = append(r.Files, f)
	}
	return r, rows.Err()
}

type ReceiptFilter struct {
	Kind       string
	Year       string
	Status     string // "", unpaid, nofile
	Category   string
	Q          string
	SupplierID int64
	ProjectID  int64
	Limit      int
}

func (s *Store) Receipts(f ReceiptFilter) ([]Receipt, error) {
	q := "SELECT " + receiptCols + " FROM receipts r WHERE 1=1"
	var args []any
	if f.Kind != "" {
		q += " AND r.kind = ?"
		args = append(args, f.Kind)
	}
	if f.Year != "" {
		q += " AND substr(r.receipt_date,1,4) = ?"
		args = append(args, f.Year)
	}
	if f.Category != "" {
		q += " AND r.category = ?"
		args = append(args, f.Category)
	}
	if f.SupplierID > 0 {
		q += " AND r.supplier_id = ?"
		args = append(args, f.SupplierID)
	}
	if f.ProjectID > 0 {
		q += " AND r.id IN (SELECT doc_id FROM project_docs WHERE kind = 'receipt' AND project_id = ?)"
		args = append(args, f.ProjectID)
	}
	switch f.Status {
	case "unpaid":
		q += " AND r.paid_at = ''"
	case "nofile":
		q += " AND NOT EXISTS (SELECT 1 FROM receipt_files x WHERE x.receipt_id = r.id)"
	}
	if t := strings.TrimSpace(f.Q); t != "" {
		cond, a := textMatch(t, "r.gross_cents", "r.supplier", "r.description", "r.external_no", "r.number", "r.notes")
		// zusätzlich Volltext: alle Wörter als Wortanfang, auch im Text der Dateien
		if fc, fa := fulltextCond(t); fc != "" {
			cond, a = "("+cond+" OR "+fc+")", append(a, fa...)
		}
		q += " AND " + cond
		args = append(args, a...)
	}
	q += " ORDER BY r.receipt_date DESC, r.id DESC"
	// Limit 0: 1000 (Listenansicht); negativ: alle (Auswertungen, Export, Abgleich)
	if f.Limit >= 0 {
		limit := f.Limit
		if limit == 0 {
			limit = 1000
		}
		q += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Receipt
	for rows.Next() {
		r, err := scanReceipt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// SaveReceipt legt einen Beleg an (mit fortlaufender Belegnummer je Jahr) oder ändert ihn.
func (s *Store) SaveReceipt(r *Receipt) error {
	c, ok := s.Category(r.Category)
	if err := r.validate(c, ok); err != nil {
		return err
	}
	r.Supplier = strings.TrimSpace(r.Supplier)
	return s.withTx(func(tx *sql.Tx) error {
		// Lieferant: unveränderter Name behält die Verknüpfung (auch nach Umbenennen des Kontakts),
		// sonst über Name/Alias zuordnen oder neu anlegen
		keep := false
		if r.ID > 0 && r.SupplierID > 0 && r.Kind == "expense" {
			var old string
			var oldID sql.NullInt64
			if err := tx.QueryRow("SELECT supplier, supplier_id FROM receipts WHERE id = ?", r.ID).Scan(&old, &oldID); err != nil {
				return err
			}
			keep = oldID.Valid && oldID.Int64 == r.SupplierID && strings.EqualFold(strings.TrimSpace(old), r.Supplier)
		}
		if !keep {
			if err := linkSupplierTx(tx, r); err != nil {
				return err
			}
		}
		if r.ID == 0 {
			if r.Source == "" {
				r.Source = "manual"
			}
			prefix := "B-" + r.Date[:4] + "-"
			if r.Kind == "income" {
				prefix = "E-" + r.Date[:4] + "-"
			}
			n, err := nextNumber(tx, "receipt:"+prefix)
			if err != nil {
				return err
			}
			r.Number = fmt.Sprintf("%s%04d", prefix, n)
			res, err := tx.Exec(`INSERT INTO receipts(number, kind, receipt_date, supplier, supplier_vat_id, external_no, description, category,
				net_cents, tax_cents, gross_cents, due_date, paid_at, payment_method, source, notes, created_at, updated_at, eur_year,
				asset_method, asset_life_years, acquired_on, disposed_on, supplier_id)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				r.Number, r.Kind, r.Date, r.Supplier, r.SupplierVatID, r.ExternalNo, r.Description, r.Category,
				r.NetCents, r.TaxCents, r.GrossCents, r.DueDate, r.PaidAt, r.PaymentMethod, r.Source, r.Notes, nowTS(), nowTS(), r.EURYear,
				r.AssetMethod, r.AssetLifeYears, r.AcquiredOn, r.DisposedOn, nullID(r.SupplierID))
			if err != nil {
				return err
			}
			r.ID, err = res.LastInsertId()
			return err
		}
		_, err := tx.Exec(`UPDATE receipts SET receipt_date=?, supplier=?, supplier_vat_id=?, external_no=?, description=?, category=?,
			net_cents=?, tax_cents=?, gross_cents=?, due_date=?, paid_at=?, payment_method=?, notes=?, source=?, updated_at=?, eur_year=?,
			asset_method=?, asset_life_years=?, acquired_on=?, disposed_on=?, supplier_id=? WHERE id=?`,
			r.Date, r.Supplier, r.SupplierVatID, r.ExternalNo, r.Description, r.Category,
			r.NetCents, r.TaxCents, r.GrossCents, r.DueDate, r.PaidAt, r.PaymentMethod, r.Notes, r.Source, nowTS(), r.EURYear,
			r.AssetMethod, r.AssetLifeYears, r.AcquiredOn, r.DisposedOn, nullID(r.SupplierID), r.ID)
		return err
	})
}

func (s *Store) SetReceiptPaid(id int64, date, method string) error {
	// Ein abweichendes EÜR-Jahr gilt nur für das bisherige Zahlungsdatum.
	_, err := s.db.Exec("UPDATE receipts SET paid_at=?, payment_method=?, eur_year='', updated_at=? WHERE id=?", date, method, nowTS(), id)
	return err
}

func (s *Store) DeleteReceipt(id int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE bank_transactions SET status='new', receipt_id=NULL WHERE receipt_id = ?", id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM project_docs WHERE kind = 'receipt' AND doc_id = ?", id); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM receipts WHERE id = ?", id)
		return err
	})
}

func (s *Store) AddReceiptFile(receiptID int64, name, mime string, data []byte) error {
	sum := sha256.Sum256(data)
	text := textextract.Text(name, mime, data) // für die Volltextsuche (Trigger aktualisiert den Index)
	_, err := s.db.Exec(`INSERT INTO receipt_files(receipt_id, name, mime, size, sha256, data, created_at, text) VALUES(?,?,?,?,?,?,?,?)`,
		receiptID, name, mime, len(data), hex.EncodeToString(sum[:]), data, nowTS(), text)
	return err
}

func (s *Store) ReceiptFileData(fileID int64) (*ReceiptFile, []byte, error) {
	f := &ReceiptFile{}
	var data []byte
	err := s.db.QueryRow("SELECT id, receipt_id, name, mime, size, sha256, created_at, data FROM receipt_files WHERE id = ?", fileID).
		Scan(&f.ID, &f.ReceiptID, &f.Name, &f.Mime, &f.Size, &f.SHA256, &f.CreatedAt, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	return f, data, err
}

func (s *Store) DeleteReceiptFile(fileID int64) error {
	_, err := s.db.Exec("DELETE FROM receipt_files WHERE id = ?", fileID)
	return err
}

// ReceiptByFileHash findet einen Beleg, zu dem dieselbe Datei schon hochgeladen wurde.
func (s *Store) ReceiptByFileHash(sum string) (int64, error) {
	var id int64
	err := s.db.QueryRow("SELECT receipt_id FROM receipt_files WHERE sha256 = ? LIMIT 1", sum).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// ---------- Ausgaberegeln ----------

type ExpenseRule struct {
	ID                int64
	Name              string
	Active            bool
	MatchCounterparty string
	MatchIBAN         string
	MatchPurpose      string
	MinCents          int64 // Beträge als positive Werte (Abbuchungsbetrag)
	MaxCents          int64
	Supplier          string
	Description       string
	Category          string
	RateBP            int64
}

// Matches prüft eine Abbuchung.
func (r *ExpenseRule) Matches(t *BankTx) bool {
	if !r.Active || t.AmountCents >= 0 {
		return false
	}
	rule := Rule{Active: true, MatchCounterparty: r.MatchCounterparty, MatchIBAN: r.MatchIBAN, MatchPurpose: r.MatchPurpose,
		MinCents: r.MinCents, MaxCents: r.MaxCents}
	pos := *t
	pos.AmountCents = -t.AmountCents
	return rule.Matches(&pos)
}

const expenseRuleCols = `id, name, active, match_counterparty, match_iban, match_purpose, min_cents, max_cents, supplier, description, category, tax_rate_bp`

func scanExpenseRule(sc scanner) (*ExpenseRule, error) {
	r := &ExpenseRule{}
	err := sc.Scan(&r.ID, &r.Name, &r.Active, &r.MatchCounterparty, &r.MatchIBAN, &r.MatchPurpose, &r.MinCents, &r.MaxCents,
		&r.Supplier, &r.Description, &r.Category, &r.RateBP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *Store) ExpenseRules() ([]ExpenseRule, error) {
	rows, err := s.db.Query("SELECT " + expenseRuleCols + " FROM expense_rules ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExpenseRule
	for rows.Next() {
		r, err := scanExpenseRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) ExpenseRule(id int64) (*ExpenseRule, error) {
	return scanExpenseRule(s.db.QueryRow("SELECT "+expenseRuleCols+" FROM expense_rules WHERE id = ?", id))
}

func (s *Store) SaveExpenseRule(r *ExpenseRule) error {
	if r.Name == "" {
		return errors.New("Name fehlt")
	}
	c, ok := s.Category(r.Category)
	if !ok || c.Kind != "expense" {
		return errors.New("bitte eine Ausgabenkategorie wählen")
	}
	if r.MatchCounterparty == "" && r.MatchIBAN == "" && r.MatchPurpose == "" {
		return errors.New("mindestens eine Bedingung (Empfänger, IBAN oder Verwendungszweck) angeben")
	}
	if c.NoInputTax {
		r.RateBP = 0
	}
	if r.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO expense_rules(name, active, match_counterparty, match_iban, match_purpose, min_cents, max_cents,
			supplier, description, category, tax_rate_bp, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.Name, r.Active, r.MatchCounterparty, r.MatchIBAN, r.MatchPurpose, r.MinCents, r.MaxCents, r.Supplier, r.Description,
			r.Category, r.RateBP, nowTS())
		if err != nil {
			return err
		}
		r.ID, err = res.LastInsertId()
		return err
	}
	_, err := s.db.Exec(`UPDATE expense_rules SET name=?, active=?, match_counterparty=?, match_iban=?, match_purpose=?, min_cents=?,
		max_cents=?, supplier=?, description=?, category=?, tax_rate_bp=? WHERE id=?`,
		r.Name, r.Active, r.MatchCounterparty, r.MatchIBAN, r.MatchPurpose, r.MinCents, r.MaxCents, r.Supplier, r.Description,
		r.Category, r.RateBP, r.ID)
	return err
}

func (s *Store) DeleteExpenseRule(id int64) error {
	_, err := s.db.Exec("DELETE FROM expense_rules WHERE id = ?", id)
	return err
}
