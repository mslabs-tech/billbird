package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"billbird/internal/money"
)

type Item struct {
	ID          int64
	Pos         int
	Description string
	QtyMilli    int64
	Unit        string
	PriceCents  int64
	RateBP      int64
	DiscountBP  int64 // Positionsrabatt in Basispunkten (10 % = 1000)
	NetCents    int64
	DepositID   int64 // Schlussrechnung: Abzug dieser Abschlagsrechnung (Position wird automatisch erzeugt)
}

type Invoice struct {
	ID         int64
	Number     string
	Kind       string // invoice | cancellation
	Status     string // draft | open | paid | cancelled
	CustomerID int64

	CustNumber, CustName, CustContact, CustStreet, CustZip, CustCity string
	CustCountry, CustEmail, CustVatID, CustBuyerRef                  string
	CustFields                                                       string // eigene Kundenfelder für das Dokument (JSON, siehe DocFields)

	IssueDate, ServiceFrom, ServiceTo, DueDate string
	Subject, Intro, Closing                    string

	SmallBusiness                  bool
	PricesGross                    bool   // Einzelpreise inkl. USt; Steuer wird je Satz herausgerechnet
	DiscountBP                     int64  // Rabatt auf die Gesamtsumme in Basispunkten (10 % = 1000)
	SkontoBP                       int64  // Skonto in Basispunkten (2 % = 200), 0 = keins
	SkontoDays                     int    // Skontofrist in Tagen ab Rechnungsdatum
	SkontoTakenCents               int64  // als Skonto abgezogener Betrag (brutto), siehe ApplySkonto
	WrittenOffCents                int64  // als Forderungsausfall ausgebuchter Betrag (brutto), siehe WriteOff
	TaxExemptCode                  string // Grund für 0-%-Positionen (exempt.go), "" = keiner
	TaxExemptNote                  string // Hinweis auf der Rechnung (§ 14 Abs. 4 Satz 1 Nr. 8 UStG)
	EURYear                        string // abweichendes EÜR-Jahr (10-Tage-Regel), sonst leer
	NetCents, TaxCents, GrossCents int64
	Currency                       string

	CancelsID     int64
	CancelsNumber string
	CancelsDate   string
	CancelledByID int64

	Source      string // manual | bank | api
	ExternalRef string
	PaidAt      string // Tag der vollständigen Zahlung
	// Summe der Zahlungen (Teilzahlungen, Erstattungen negativ) bzw. der Zahlungen auf die stornierte Rechnung
	PaidCents, CancelsPaidCents int64

	SellerSnapshot string
	CreatedAt      string
	FinalizedAt    string

	SentAt          string
	RecurringID     int64
	RecurringPeriod string

	Category string // eigene Kategorie (Position Umsatzerlöse), auch nach Festschreiben änderbar

	DocType    string  // "" = Rechnung, deposit = Abschlagsrechnung, final = Schlussrechnung (deposits.go)
	QuoteID    int64   // Abschlagsrechnung: Angebot, auf das sie sich bezieht
	DepositIDs []int64 // Schlussrechnung: abgezogene Abschlagsrechnungen (beim Speichern → Abzugspositionen)
	Deposits   []DepositRef

	Items []Item
}

func (i *Invoice) IsDraft() bool { return i.FinalizedAt == "" }

// RefundPending: Stornorechnung zu einer bezahlten Rechnung, deren Erstattung noch
// nicht geflossen ist. Sie zählt in der EÜR erst ab dem Erstattungsdatum (§ 11 Abs. 2 EStG).
func (i Invoice) RefundPending() bool { return i.Kind == "cancellation" && i.Status == "open" }

func (i *Invoice) Overdue() bool {
	return i.Status == "open" && i.DueDate != "" && i.DueDate < Today()
}

// Seller liefert die Firmendaten, wie sie beim Festschreiben galten.
func (i *Invoice) Seller(fallback Settings) Settings {
	if i.SellerSnapshot == "" {
		return fallback
	}
	var s Settings
	if json.Unmarshal([]byte(i.SellerSnapshot), &s) != nil {
		return fallback
	}
	return s
}

func (i *Invoice) TaxGroups() []money.TaxGroup {
	if i.PricesGross {
		_, _, g, _ := money.TotalsGross(i.lines(), i.SmallBusiness, i.DiscountBP)
		return g
	}
	_, _, g := money.Totals(i.lines(), i.SmallBusiness, i.DiscountBP)
	return g
}

func (it Item) line() money.Line {
	return money.Line{QtyMilli: it.QtyMilli, PriceCents: it.PriceCents, RateBP: it.RateBP, DiscountBP: it.DiscountBP}
}

// LineAmount ist der Zeilenbetrag nach Positionsrabatt im Preis-Modus der Rechnung (bei Bruttopreisen brutto).
func (it Item) LineAmount() int64 { return it.line().Amount() }

// LineDiscount ist der Positionsrabatt in Cent im Preis-Modus der Rechnung.
func (it Item) LineDiscount() int64 {
	return money.LineNet(it.QtyMilli, it.PriceCents) - it.LineAmount()
}

// HasLineDiscount: mindestens eine Position hat einen Rabatt.
func (i *Invoice) HasLineDiscount() bool {
	for _, it := range i.Items {
		if it.DiscountBP != 0 {
			return true
		}
	}
	return false
}

// Subtotal ist die Summe der Zeilenbeträge vor dem Rabatt auf die Gesamtsumme (bei Bruttopreisen brutto).
func (i *Invoice) Subtotal() int64 {
	var sum int64
	for _, it := range i.Items {
		sum += it.LineAmount()
	}
	return sum
}

// TotalDiscount ist der Rabatt auf die Gesamtsumme in Cent: bei Bruttopreisen brutto (Zwischensumme −
// Gesamtbetrag), sonst netto (Zwischensumme − Summe netto). Je Steuersatz einzeln gerundet, siehe money.Totals.
func (i *Invoice) TotalDiscount() int64 {
	if i.PricesGross && !i.SmallBusiness {
		return i.Subtotal() - i.GrossCents
	}
	return i.Subtotal() - i.NetCents
}

func (i *Invoice) lines() []money.Line {
	l := make([]money.Line, len(i.Items))
	for k, it := range i.Items {
		l[k] = it.line()
	}
	return l
}

// SmallAmountLimitCents: Grenze der Kleinbetragsrechnung (§ 33 UStDV), brutto.
const SmallAmountLimitCents = 25000

// Grenzen für Rechnungen. Sie liegen weit über dem, was eine kleine Firma braucht,
// und halten alle Zwischenergebnisse (Menge × Preis, Basis × Steuersatz) sicher im
// Bereich von int64.
const (
	MaxItems      = 500
	MaxQtyMilli   = 1_000_000_000     // 1 Mio. Einheiten
	MaxPriceCents = 1_000_000_000     // 10 Mio. € je Einheit
	MaxTotalCents = 1_000_000_000_000 // 10 Mrd. € Nettosumme
)

// Validate prüft Positionen, Beträge und Datumsangaben, bevor gerechnet wird.
func (i *Invoice) Validate() error {
	if len(i.Items) > MaxItems {
		return invalidf("höchstens %d Positionen je Rechnung", MaxItems)
	}
	var sum int64
	for k, it := range i.Items {
		p := k + 1
		if strings.TrimSpace(it.Description) == "" {
			return invalidf("Position %d: Beschreibung fehlt", p)
		}
		if it.QtyMilli == 0 {
			return invalidf("Position %d: Menge darf nicht 0 sein", p)
		}
		if abs64(it.QtyMilli) > MaxQtyMilli || abs64(it.PriceCents) > MaxPriceCents {
			return invalidf("Position %d: Menge oder Preis außerhalb des zulässigen Bereichs", p)
		}
		if it.RateBP < 0 || it.RateBP > 10000 {
			return invalidf("Position %d: Steuersatz ungültig", p)
		}
		if it.DiscountBP < 0 || it.DiscountBP > 10000 {
			return invalidf("Position %d: Rabatt muss zwischen 0 und 100 %% liegen", p)
		}
		sum += it.LineAmount()
		if abs64(sum) > MaxTotalCents {
			return invalidf("Rechnungssumme außerhalb des zulässigen Bereichs")
		}
	}
	if i.DiscountBP < 0 || i.DiscountBP > 10000 {
		return invalidf("der Rabatt auf die Gesamtsumme muss zwischen 0 und 100 %% liegen")
	}
	if i.SkontoBP < 0 || i.SkontoBP > 9999 || i.SkontoDays < 0 || i.SkontoDays > 365 {
		return invalidf("Skonto ungültig: Prozentsatz unter 100 %%, Frist höchstens 365 Tage")
	}
	if (i.SkontoBP > 0) != (i.SkontoDays > 0) {
		return invalidf("für Skonto bitte Prozentsatz und Frist angeben (oder beides leer lassen)")
	}
	if err := i.NormalizeExemption(); err != nil {
		return err
	}
	if i.SkontoBP > 0 && i.Kind == "cancellation" {
		return invalidf("Stornorechnungen haben kein Skonto")
	}
	if d := i.SkontoDate(); d != "" && i.DueDate != "" && d > i.DueDate {
		return invalidf("die Skontofrist (%s) endet nach der Fälligkeit (%s)", germanDate(d), germanDate(i.DueDate))
	}
	if i.DocType == "final" && sum < 0 {
		return invalidf("die abgezogenen Abschläge sind höher als der Betrag der Schlussrechnung – bitte Positionen oder Abschläge prüfen")
	}
	if i.Kind != "cancellation" && sum < 0 {
		return invalidf("der Rechnungsbetrag darf nicht negativ sein – für Korrekturen bitte stornieren")
	}
	for _, d := range []struct{ name, v string }{{"Rechnungsdatum", i.IssueDate}, {"Leistungsbeginn", i.ServiceFrom},
		{"Leistungsende", i.ServiceTo}, {"Fälligkeit", i.DueDate}, {"Zahlungsdatum", i.PaidAt}} {
		if d.v != "" {
			if _, err := time.Parse("2006-01-02", d.v); err != nil {
				return invalidf("%s ungültig: %s", d.name, d.v)
			}
		}
	}
	if i.ServiceFrom != "" && i.ServiceTo != "" && i.ServiceTo < i.ServiceFrom {
		return invalidf("das Leistungsende liegt vor dem Leistungsbeginn")
	}
	if i.IssueDate != "" && i.DueDate != "" && i.DueDate < i.IssueDate {
		return invalidf("die Fälligkeit liegt vor dem Rechnungsdatum")
	}
	return nil
}

// Recalc berechnet Positions- und Gesamtbeträge neu.
func (i *Invoice) Recalc() {
	for k := range i.Items {
		i.Items[k].Pos = k + 1
		if i.SmallBusiness {
			i.Items[k].RateBP = 0
		}
		i.Items[k].NetCents = i.Items[k].LineAmount()
	}
	if i.PricesGross {
		// Zeilen-Netto anteilig, Summe je Satz = Summe der Zeilen vor Gesamtrabatt (EN 16931 BR-CO-10, BR-S-08)
		net, tax, _, lineNets := money.TotalsGross(i.lines(), i.SmallBusiness, i.DiscountBP)
		for k := range i.Items {
			i.Items[k].NetCents = lineNets[k]
		}
		i.NetCents, i.TaxCents, i.GrossCents = net, tax, net+tax
		return
	}
	net, tax, _ := money.Totals(i.lines(), i.SmallBusiness, i.DiscountBP)
	i.NetCents, i.TaxCents, i.GrossCents = net, tax, net+tax
}

// ApplyCustomer übernimmt die Kundendaten in die Rechnung.
func (i *Invoice) ApplyCustomer(c *Customer) {
	i.CustomerID = c.ID
	i.CustNumber, i.CustName, i.CustContact = c.Number, c.Name, c.Contact
	i.CustStreet, i.CustZip, i.CustCity, i.CustCountry = c.Street, c.Zip, c.City, c.Country
	i.CustEmail, i.CustVatID, i.CustBuyerRef = c.Email, c.VatID, c.BuyerRef
	i.CustFields = c.DocFields
}

const invoiceCols = `i.id, COALESCE(i.number,''), i.kind, i.status, COALESCE(i.customer_id,0),
	i.cust_number, i.cust_name, i.cust_contact, i.cust_street, i.cust_zip, i.cust_city, i.cust_country, i.cust_email, i.cust_vat_id, i.cust_buyer_ref,
	i.issue_date, i.service_from, i.service_to, i.due_date, i.subject, i.intro, i.closing,
	i.small_business, i.net_cents, i.tax_cents, i.gross_cents, i.currency,
	COALESCE(i.cancels_id,0), COALESCE(c.number,''), COALESCE(c.issue_date,''),
	COALESCE((SELECT x.id FROM invoices x WHERE x.cancels_id = i.id), 0),
	i.source, COALESCE(i.external_ref,''), COALESCE(i.paid_at,''), i.seller_snapshot, i.created_at, COALESCE(i.finalized_at,''),
	COALESCE(i.sent_at,''), COALESCE(i.recurring_id,0), COALESCE(i.recurring_period,''), i.category, i.eur_year, i.prices_gross, i.discount_bp, i.skonto_bp, i.skonto_days, i.tax_exempt_code, i.tax_exempt_note,
	COALESCE((SELECT d.amount_cents FROM invoice_deductions d WHERE d.invoice_id = i.id AND d.kind = 'skonto'), 0),
	COALESCE((SELECT d.amount_cents FROM invoice_deductions d WHERE d.invoice_id = i.id AND d.kind = 'bad_debt'), 0),
	` + paidSQL + `, ` + cancelsPaidSQL + `, i.cust_fields, i.doc_type, COALESCE(i.quote_id, 0)`

const invoiceFrom = ` FROM invoices i LEFT JOIN invoices c ON c.id = i.cancels_id `

func scanInvoice(r scanner) (*Invoice, error) {
	i := &Invoice{}
	err := r.Scan(&i.ID, &i.Number, &i.Kind, &i.Status, &i.CustomerID,
		&i.CustNumber, &i.CustName, &i.CustContact, &i.CustStreet, &i.CustZip, &i.CustCity, &i.CustCountry, &i.CustEmail, &i.CustVatID, &i.CustBuyerRef,
		&i.IssueDate, &i.ServiceFrom, &i.ServiceTo, &i.DueDate, &i.Subject, &i.Intro, &i.Closing,
		&i.SmallBusiness, &i.NetCents, &i.TaxCents, &i.GrossCents, &i.Currency,
		&i.CancelsID, &i.CancelsNumber, &i.CancelsDate, &i.CancelledByID,
		&i.Source, &i.ExternalRef, &i.PaidAt, &i.SellerSnapshot, &i.CreatedAt, &i.FinalizedAt,
		&i.SentAt, &i.RecurringID, &i.RecurringPeriod, &i.Category, &i.EURYear, &i.PricesGross, &i.DiscountBP, &i.SkontoBP, &i.SkontoDays, &i.TaxExemptCode, &i.TaxExemptNote, &i.SkontoTakenCents, &i.WrittenOffCents,
		&i.PaidCents, &i.CancelsPaidCents, &i.CustFields, &i.DocType, &i.QuoteID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return i, err
}

type querier interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func getInvoice(q querier, id int64) (*Invoice, error) {
	inv, err := scanInvoice(q.QueryRow("SELECT "+invoiceCols+invoiceFrom+"WHERE i.id = ?", id))
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(`SELECT id, pos, description, quantity_milli, unit, unit_price_cents, tax_rate_bp, discount_bp, net_cents, COALESCE(deposit_id, 0)
		FROM invoice_items WHERE invoice_id = ? ORDER BY pos`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Pos, &it.Description, &it.QtyMilli, &it.Unit, &it.PriceCents, &it.RateBP, &it.DiscountBP, &it.NetCents, &it.DepositID); err != nil {
			return nil, err
		}
		inv.Items = append(inv.Items, it)
		if it.DepositID != 0 && !slices.Contains(inv.DepositIDs, it.DepositID) {
			inv.DepositIDs = append(inv.DepositIDs, it.DepositID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if inv.DocType == "final" && len(inv.DepositIDs) > 0 {
		if inv.Deposits, err = depositRefs(q, inv.DepositIDs); err != nil {
			return nil, err
		}
	}
	return inv, nil
}

func (s *Store) Invoice(id int64) (*Invoice, error) { return getInvoice(s.db, id) }

func (s *Store) InvoiceByExternalRef(ref string) (*Invoice, error) {
	var id int64
	err := s.db.QueryRow("SELECT id FROM invoices WHERE external_ref = ?", ref).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.Invoice(id)
}

type InvoiceFilter struct {
	Status     string // "", draft, open, overdue, paid, cancelled
	Kind       string // "", invoice, cancellation
	CustomerID int64
	ProjectID  int64 // nur Rechnungen dieses Projekts
	Year       string
	From, To   string // Rechnungsdatum von/bis (JJJJ-MM-TT, jeweils einschließlich)
	// Q sucht in Nummer, Kunde (Name, Nummer), Betreff, externer ID und Positionstexten; ein Betrag wie
	// „319,00“ findet außerdem Rechnungen mit diesem Gesamtbetrag (auch als Storno).
	Q     string
	Limit int
}

func (s *Store) Invoices(f InvoiceFilter) ([]Invoice, error) {
	var where []string
	var args []any
	switch f.Status {
	case "":
	case "overdue":
		where = append(where, "i.status = 'open' AND i.due_date <> '' AND i.due_date < ?")
		args = append(args, Today())
	default:
		where = append(where, "i.status = ?")
		args = append(args, f.Status)
	}
	if f.Kind != "" {
		where = append(where, "i.kind = ?")
		args = append(args, f.Kind)
	}
	if f.CustomerID > 0 {
		where = append(where, "i.customer_id = ?")
		args = append(args, f.CustomerID)
	}
	if f.ProjectID > 0 {
		where = append(where, "i.id IN (SELECT doc_id FROM project_docs WHERE kind = 'invoice' AND project_id = ?)")
		args = append(args, f.ProjectID)
	}
	if f.Year != "" {
		where = append(where, "substr(i.issue_date, 1, 4) = ?")
		args = append(args, f.Year)
	}
	if f.From != "" {
		where = append(where, "i.issue_date <> '' AND i.issue_date >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "i.issue_date <> '' AND i.issue_date <= ?")
		args = append(args, f.To)
	}
	if text := strings.TrimSpace(f.Q); text != "" {
		cond, a := textMatch(text, "i.gross_cents", "COALESCE(i.number,'')", "i.cust_name", "i.cust_number", "i.subject",
			"COALESCE(i.external_ref,'')", "(SELECT group_concat(it.description, char(31)) FROM invoice_items it WHERE it.invoice_id = i.id)")
		where = append(where, cond)
		args = append(args, a...)
	}
	q := "SELECT " + invoiceCols + invoiceFrom
	if len(where) > 0 {
		q += "WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY (i.finalized_at IS NULL) DESC, i.issue_date DESC, i.id DESC"
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invoice
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

type Stats struct {
	OpenCount, OverdueCount, DraftCount int
	OpenCents, OverdueCents             int64
	UnmatchedTx                         int
}

func (s *Store) Stats() (Stats, error) {
	var st Stats
	// offene Beträge abzüglich Teilzahlungen
	err := s.db.QueryRow(`SELECT
		COALESCE(SUM(status='open' AND kind='invoice'),0), COALESCE(SUM(CASE WHEN status='open' AND kind='invoice' THEN open END),0),
		COALESCE(SUM(status='open' AND kind='invoice' AND due_date <> '' AND due_date < ?),0),
		COALESCE(SUM(CASE WHEN status='open' AND kind='invoice' AND due_date <> '' AND due_date < ? THEN open END),0),
		COALESCE(SUM(status='draft'),0)
		FROM (SELECT i.*, i.gross_cents - `+paidSQL+` AS open FROM invoices i)`, Today(), Today()).
		Scan(&st.OpenCount, &st.OpenCents, &st.OverdueCount, &st.OverdueCents, &st.DraftCount)
	if err != nil {
		return st, err
	}
	err = s.db.QueryRow("SELECT COUNT(*) FROM bank_transactions WHERE status = 'new'").Scan(&st.UnmatchedTx)
	return st, err
}

func insertItems(tx *sql.Tx, inv *Invoice) error {
	for _, it := range inv.Items {
		if _, err := tx.Exec(`INSERT INTO invoice_items(invoice_id, pos, description, quantity_milli, unit, unit_price_cents, tax_rate_bp, discount_bp, net_cents, deposit_id)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, inv.ID, it.Pos, it.Description, it.QtyMilli, it.Unit, it.PriceCents, it.RateBP, it.DiscountBP, it.NetCents, nullID(it.DepositID)); err != nil {
			return err
		}
	}
	return nil
}

func insertInvoice(tx *sql.Tx, inv *Invoice) error {
	if err := applyDeposits(tx, inv); err != nil {
		return err
	}
	if err := inv.Validate(); err != nil {
		return err
	}
	inv.Recalc()
	if inv.Currency == "" {
		inv.Currency = "EUR"
	}
	if inv.Kind == "" {
		inv.Kind = "invoice"
	}
	if inv.Source == "" {
		inv.Source = "manual"
	}
	if err := checkInvoiceCategory(tx, inv); err != nil {
		return err
	}
	res, err := tx.Exec(`INSERT INTO invoices(kind, status, customer_id, cust_number, cust_name, cust_contact, cust_street, cust_zip, cust_city,
		cust_country, cust_email, cust_vat_id, cust_buyer_ref, issue_date, service_from, service_to, due_date, subject, intro, closing,
		small_business, net_cents, tax_cents, gross_cents, currency, cancels_id, source, external_ref, paid_at, created_at,
		recurring_id, recurring_period, category, prices_gross, discount_bp, skonto_bp, skonto_days, tax_exempt_code, tax_exempt_note, cust_fields, doc_type, quote_id)
		VALUES(?, 'draft', ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		inv.Kind, nullID(inv.CustomerID), inv.CustNumber, inv.CustName, inv.CustContact, inv.CustStreet, inv.CustZip, inv.CustCity,
		inv.CustCountry, inv.CustEmail, inv.CustVatID, inv.CustBuyerRef, inv.IssueDate, inv.ServiceFrom, inv.ServiceTo, inv.DueDate,
		inv.Subject, inv.Intro, inv.Closing, inv.SmallBusiness, inv.NetCents, inv.TaxCents, inv.GrossCents, inv.Currency,
		nullID(inv.CancelsID), inv.Source, nullStr(inv.ExternalRef), nullStr(inv.PaidAt), nowTS(),
		nullID(inv.RecurringID), nullStr(inv.RecurringPeriod), inv.Category, inv.PricesGross, inv.DiscountBP, inv.SkontoBP, inv.SkontoDays, inv.TaxExemptCode, inv.TaxExemptNote, inv.CustFields, inv.DocType, nullID(inv.QuoteID))
	if err != nil {
		return err
	}
	if inv.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	inv.Status = "draft"
	return insertItems(tx, inv)
}

// CreateDraft legt einen Rechnungsentwurf an.
func (s *Store) CreateDraft(inv *Invoice) error {
	return s.withTx(func(tx *sql.Tx) error { return insertInvoice(tx, inv) })
}

// UpdateDraft speichert einen Entwurf (Kopf und alle Positionen).
func (s *Store) UpdateDraft(inv *Invoice) error {
	return s.withTx(func(tx *sql.Tx) error {
		var fin sql.NullString
		if err := tx.QueryRow("SELECT finalized_at FROM invoices WHERE id = ?", inv.ID).Scan(&fin); err != nil {
			return err
		}
		if fin.Valid {
			return ErrNotDraft
		}
		if err := applyDeposits(tx, inv); err != nil {
			return err
		}
		if err := inv.Validate(); err != nil {
			return err
		}
		inv.Recalc()
		if err := checkInvoiceCategory(tx, inv); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE invoices SET category=?, customer_id=?, cust_number=?, cust_name=?, cust_contact=?, cust_street=?, cust_zip=?, cust_city=?,
			cust_country=?, cust_email=?, cust_vat_id=?, cust_buyer_ref=?, cust_fields=?, issue_date=?, service_from=?, service_to=?, due_date=?, subject=?,
			intro=?, closing=?, small_business=?, prices_gross=?, discount_bp=?, skonto_bp=?, skonto_days=?, tax_exempt_code=?, tax_exempt_note=?, net_cents=?, tax_cents=?, gross_cents=?, doc_type=? WHERE id=?`,
			inv.Category, nullID(inv.CustomerID), inv.CustNumber, inv.CustName, inv.CustContact, inv.CustStreet, inv.CustZip, inv.CustCity,
			inv.CustCountry, inv.CustEmail, inv.CustVatID, inv.CustBuyerRef, inv.CustFields, inv.IssueDate, inv.ServiceFrom, inv.ServiceTo, inv.DueDate,
			inv.Subject, inv.Intro, inv.Closing, inv.SmallBusiness, inv.PricesGross, inv.DiscountBP, inv.SkontoBP, inv.SkontoDays, inv.TaxExemptCode, inv.TaxExemptNote, inv.NetCents, inv.TaxCents, inv.GrossCents, inv.DocType, inv.ID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM invoice_items WHERE invoice_id = ?", inv.ID); err != nil {
			return err
		}
		return insertItems(tx, inv)
	})
}

func (s *Store) DeleteDraft(id int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE bank_transactions SET status='new', invoice_id=NULL, rule_id=NULL WHERE invoice_id = ?", id); err != nil {
			return err
		}
		// Rechnung aus einem Angebot gelöscht: Angebot wieder „angenommen“, damit es erneut berechnet werden kann
		if _, err := tx.Exec("UPDATE quotes SET status='accepted', invoice_id=NULL WHERE invoice_id = ?", id); err != nil {
			return err
		}
		// abgerechnete Zeiten wieder abrechenbar, Projektzuordnung weg
		if err := releaseTimes(tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM project_docs WHERE kind = 'invoice' AND doc_id = ?", id); err != nil {
			return err
		}
		res, err := tx.Exec("DELETE FROM invoices WHERE id = ? AND finalized_at IS NULL", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotDraft
		}
		return nil
	})
}

// Renderer erzeugt PDF und E-Rechnungs-XML für eine festzuschreibende Rechnung.
type Renderer func(inv *Invoice, seller Settings) (pdf, xml []byte, err error)

// Finalize vergibt die nächste fortlaufende Rechnungsnummer, erzeugt die
// Dokumente und schreibt die Rechnung unveränderlich fest – alles in einer
// Transaktion, damit keine Nummer verloren geht.
func (s *Store) Finalize(id int64, render Renderer) (*Invoice, error) {
	var out *Invoice
	err := s.withTx(func(tx *sql.Tx) error {
		inv, err := getInvoice(tx, id)
		if err != nil {
			return err
		}
		if !inv.IsDraft() {
			return ErrNotDraft
		}
		if err := finalizeTx(tx, inv, render, &out); err != nil {
			return err
		}
		return s.storeTimesheet(tx, out)
	})
	return out, err
}

func finalizeTx(tx *sql.Tx, inv *Invoice, render Renderer, out **Invoice) error {
	if len(inv.Items) == 0 {
		return errors.New("die Rechnung hat keine Positionen")
	}
	if strings.TrimSpace(inv.CustName) == "" {
		return errors.New("kein Rechnungsempfänger angegeben")
	}
	seller, err := loadDocumentSettings(tx)
	if err != nil {
		return err
	}
	if m := seller.Missing(); len(m) > 0 {
		return errors.New("in den Einstellungen fehlen Pflichtangaben: " + strings.Join(m, ", "))
	}
	// Ein Entwurf von vor dem Wechsel der Kleinunternehmer-Einstellung hätte den falschen
	// Steuerausweis. Stornos übernehmen bewusst die Einstellung der Originalrechnung.
	if inv.Kind == "invoice" && inv.SmallBusiness != seller.SmallBusiness {
		return invalidf("die Kleinunternehmer-Einstellung hat sich seit dem Anlegen des Entwurfs geändert – bitte den Entwurf öffnen, prüfen und speichern")
	}
	if err := inv.Validate(); err != nil {
		return err
	}
	// § 14 Abs. 4 Nr. 1 UStG: vollständige Anschrift des Empfängers. Ohne Anschrift nur
	// Kleinbetragsrechnungen bis 250 € brutto (§ 33 UStDV). Stornos übernehmen das Original.
	if inv.Kind == "invoice" && inv.GrossCents > SmallAmountLimitCents &&
		(strings.TrimSpace(inv.CustStreet) == "" || strings.TrimSpace(inv.CustZip) == "" || strings.TrimSpace(inv.CustCity) == "") {
		return invalidf("bei Rechnungen über 250 € ist die vollständige Anschrift des Empfängers Pflicht (Straße, PLZ, Ort)")
	}
	if inv.IssueDate == "" {
		inv.IssueDate = Today()
	}
	issue, err := time.ParseInLocation("2006-01-02", inv.IssueDate, Loc)
	if err != nil {
		return errors.New("ungültiges Rechnungsdatum")
	}
	// Abschlagsrechnung: Die Leistung ist noch nicht erbracht, ein Leistungsdatum wird nicht unterstellt.
	if inv.ServiceFrom == "" && inv.DocType != "deposit" {
		inv.ServiceFrom = inv.IssueDate
	}
	if err := checkDepositsAtFinalize(tx, inv); err != nil {
		return err
	}
	if inv.DueDate == "" && inv.Kind == "invoice" {
		var cust *Customer
		if inv.CustomerID > 0 {
			if c, err := scanCustomer(tx.QueryRow("SELECT "+customerCols+" FROM customers WHERE id = ?", inv.CustomerID)); err == nil {
				cust = c
			}
		}
		inv.DueDate = issue.AddDate(0, 0, TermsFor(cust, seller).PaymentDays).Format("2006-01-02")
	}
	// Bankumsatz schon zugeordnet? Dann ist die Rechnung bereits bezahlt.
	if inv.PaidAt == "" {
		var d sql.NullString
		tx.QueryRow("SELECT MAX(booking_date) FROM bank_transactions WHERE invoice_id = ?", inv.ID).Scan(&d)
		inv.PaidAt = d.String
	}
	// Schon bezahlt: eine Skontobedingung ergibt keinen Sinn mehr und stünde irreführend auf dem Beleg.
	if inv.PaidAt != "" {
		inv.SkontoBP, inv.SkontoDays = 0, 0
	}
	if d := inv.SkontoDate(); d != "" && inv.DueDate != "" && d > inv.DueDate {
		return invalidf("die Skontofrist (%s) endet nach der Fälligkeit (%s) – Frist oder Zahlungsziel anpassen", germanDate(d), germanDate(inv.DueDate))
	}
	// 0-%-Positionen brauchen einen Hinweis auf die Steuerbefreiung; ohne solche Positionen keinen Hinweis
	switch {
	case !inv.NeedsExemption():
		inv.TaxExemptCode, inv.TaxExemptNote = "", ""
	case inv.TaxExemptCode == "":
		return invalidf("Positionen mit 0 %% Umsatzsteuer brauchen einen Hinweis auf die Steuerbefreiung (§ 14 Abs. 4 Satz 1 Nr. 8 UStG) – bitte unter „Steuerbefreiung“ den Grund wählen")
	}
	year := issue.Format("2006")
	n, err := nextNumber(tx, "invoice:"+seller.InvoiceNumberPrefix(year))
	if err != nil {
		return err
	}
	inv.Number = seller.FormatInvoiceNumber(year, n)
	inv.Recalc()
	inv.FinalizedAt = nowTS() // vor dem Rendern: Erstellungszeitpunkt im PDF
	pdf, xml, err := render(inv, seller)
	if err != nil {
		inv.FinalizedAt = ""
		return err
	}
	snap, _ := json.Marshal(seller)
	inv.SellerSnapshot = string(snap)
	// Nichts zu zahlen (z. B. Schlussrechnung, deren Abschläge alles abdecken): erledigt am Rechnungsdatum –
	// sonst bliebe sie für immer offen, würde überfällig und gemahnt. Erst nach dem Rendern, damit der Beleg
	// keinen Zahlungsvermerk trägt.
	if inv.Kind == "invoice" && inv.GrossCents == 0 && inv.PaidAt == "" {
		inv.PaidAt = inv.IssueDate
	}
	inv.Status = "open"
	if inv.PaidAt != "" || inv.Kind == "cancellation" {
		inv.Status = "paid"
	}
	_, err = tx.Exec(`UPDATE invoices SET number=?, status=?, issue_date=?, service_from=?, due_date=?, paid_at=?, skonto_bp=?, skonto_days=?,
		tax_exempt_code=?, tax_exempt_note=?,
		net_cents=?, tax_cents=?, gross_cents=?, seller_snapshot=?, pdf=?, xml=?, finalized_at=? WHERE id=?`,
		inv.Number, inv.Status, inv.IssueDate, inv.ServiceFrom, inv.DueDate, nullStr(inv.PaidAt), inv.SkontoBP, inv.SkontoDays,
		inv.TaxExemptCode, inv.TaxExemptNote,
		inv.NetCents, inv.TaxCents, inv.GrossCents, inv.SellerSnapshot, pdf, xml, inv.FinalizedAt, inv.ID)
	if err != nil {
		return err
	}
	// Schon bei Anlage bezahlt (Bankbuchung, Stripe, API): eine Zahlung über den ganzen Betrag
	if inv.PaidAt != "" && inv.Kind == "invoice" && inv.GrossCents != 0 {
		var bankTx sql.NullInt64
		tx.QueryRow("SELECT MIN(id) FROM bank_transactions WHERE invoice_id = ?", inv.ID).Scan(&bankTx)
		src := "manual"
		switch {
		case bankTx.Valid:
			src = "bank"
		case inv.Source == "api" || inv.Source == "stripe":
			src = inv.Source
		}
		if _, err := tx.Exec(`INSERT INTO invoice_payments(invoice_id, paid_on, amount_cents, net_cents, tax_cents, bank_tx_id, source, note, created_at)
			VALUES(?,?,?,?,?,?,?,'',?)`, inv.ID, inv.PaidAt[:10], inv.GrossCents, inv.NetCents, inv.TaxCents, bankTx, src, nowTS()); err != nil {
			return err
		}
		inv.PaidCents = inv.GrossCents
	}
	*out = inv
	return nil
}

// Cancel erstellt eine Stornorechnung mit negativen Beträgen und markiert das
// Original als storniert.
func (s *Store) Cancel(id int64, render Renderer) (*Invoice, error) {
	var out *Invoice
	err := s.withTx(func(tx *sql.Tx) error {
		orig, err := getInvoice(tx, id)
		if err != nil {
			return err
		}
		if orig.IsDraft() {
			return errors.New("Entwürfe werden gelöscht, nicht storniert")
		}
		if orig.Kind != "invoice" || orig.Status == "cancelled" {
			return errors.New("diese Rechnung kann nicht storniert werden")
		}
		if orig.WrittenOffCents != 0 {
			return invalidf("die Rechnung ist als Forderungsausfall ausgebucht – bitte zuerst die Ausbuchung zurücknehmen")
		}
		if fin := finalUsing(tx, orig.ID, 0); fin != "" {
			return invalidf("die Abschlagsrechnung ist in der Schlussrechnung %s abgezogen – bitte zuerst die Schlussrechnung stornieren", fin)
		}
		st := *orig
		st.ID, st.Number, st.Kind, st.CancelsID = 0, "", "cancellation", orig.ID
		st.CancelsNumber, st.CancelsDate = orig.Number, orig.IssueDate
		st.IssueDate, st.DueDate, st.PaidAt, st.FinalizedAt, st.SellerSnapshot = Today(), "", "", "", ""
		st.ExternalRef, st.Source, st.RecurringID, st.RecurringPeriod, st.SentAt = "", "manual", 0, "", ""
		st.SkontoBP, st.SkontoDays, st.SkontoTakenCents, st.WrittenOffCents = 0, 0, 0, 0
		st.Subject = "Stornorechnung zu Rechnung " + orig.Number
		st.Intro = "Hiermit stornieren wir die Rechnung " + orig.Number + " vom " + germanDate(orig.IssueDate) + " vollständig."
		st.Closing = ""
		// Das Storno ist eine eigene Belegart; die Abzugspositionen einer Schlussrechnung werden mit umgekehrt,
		// verweisen aber nicht mehr auf die Abschläge (die damit wieder frei sind).
		st.DocType, st.QuoteID, st.DepositIDs, st.Deposits = "", 0, nil, nil
		st.Items = make([]Item, len(orig.Items))
		for k, it := range orig.Items {
			it.ID, it.DepositID = 0, 0
			it.QtyMilli = -it.QtyMilli
			st.Items[k] = it
		}
		if err := insertInvoice(tx, &st); err != nil {
			return err
		}
		if err := finalizeTx(tx, &st, render, &out); err != nil {
			return err
		}
		// Storno gehört zum selben Projekt; mit der Rechnung abgerechnete Zeiten werden wieder abrechenbar
		if _, err := tx.Exec(`INSERT INTO project_docs(kind, doc_id, project_id)
			SELECT 'invoice', ?, project_id FROM project_docs WHERE kind = 'invoice' AND doc_id = ?`, st.ID, orig.ID); err != nil {
			return err
		}
		if err := releaseTimes(tx, orig.ID); err != nil {
			return err
		}
		if orig.PaidCents != 0 {
			// Wurde auf das Original (ganz oder teilweise) gezahlt, muss das erstattet werden.
			// Für die EÜR zählt der Abfluss (§ 11 Abs. 2 EStG): bis zur Erstattung bleibt das
			// Storno offen und ohne Zahlungsdatum, siehe AddPayment.
			if _, err := tx.Exec("UPDATE invoices SET status = 'open' WHERE id = ?", out.ID); err != nil {
				return err
			}
			out.Status = "open"
			out.CancelsPaidCents = orig.PaidCents
		}
		_, err = tx.Exec("UPDATE invoices SET status = 'cancelled' WHERE id = ?", orig.ID)
		return err
	})
	return out, err
}

func germanDate(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.Format("02.01.2006")
}

// SetPaid setzt oder entfernt den Zahlungseingang einer Rechnung bzw. das
// Erstattungsdatum einer Stornorechnung. Mit Datum wird der noch offene Betrag als
// Zahlung an diesem Tag erfasst (bzw. bei genau einer Zahlung deren Datum geändert);
// ohne Datum werden alle Zahlungen zurückgenommen. Erstattungen gibt es nur, wenn auf
// die stornierte Rechnung gezahlt wurde, und nicht vor deren Zahlungseingang.
func (s *Store) SetPaid(id int64, date string) error {
	return s.withTx(func(tx *sql.Tx) error {
		ps, err := loadPaymentState(tx, id)
		if err != nil {
			return err
		}
		inv := ps.inv
		if inv.IsDraft() || (inv.Kind != "invoice" && inv.Kind != "cancellation") || (inv.Status != "open" && inv.Status != "paid") {
			return errors.New("Zahlungsstatus kann für diese Rechnung nicht geändert werden")
		}
		if inv.Kind == "cancellation" && ps.target == 0 {
			return invalidf("die stornierte Rechnung war nicht bezahlt – es gibt nichts zu erstatten")
		}
		if date == "" {
			return deletePaymentsTx(tx, id, "1=1")
		}
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return invalidf("Datum ungültig: %s", date)
		}
		if open := ps.target - ps.paid; open != 0 {
			_, err := addPaymentTx(tx, id, date, open, 0, "manual", "")
			return err
		}
		// schon vollständig bezahlt: Datum ändern, wenn es genau eine Zahlung gibt
		var n int
		var pid int64
		tx.QueryRow("SELECT COUNT(*), COALESCE(MAX(id),0) FROM invoice_payments WHERE invoice_id = ?", id).Scan(&n, &pid)
		if n == 0 {
			return invalidf("auf diese Rechnung ist nichts zu zahlen")
		}
		if n != 1 {
			return invalidf("die Rechnung wurde in mehreren Teilen bezahlt – bitte die einzelnen Zahlungen ändern")
		}
		if inv.Kind == "cancellation" && date < ps.lastOrig {
			return invalidf("die Erstattung kann nicht vor dem Zahlungseingang (%s) liegen", germanDate(ps.lastOrig))
		}
		if _, err := tx.Exec("UPDATE invoice_payments SET paid_on = ? WHERE id = ?", date, pid); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE invoice_deductions SET on_date = ? WHERE invoice_id = ?", date, id); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE invoices SET paid_at = ?, eur_year = '' WHERE id = ?", date, id)
		return err
	})
}

// Documents liefert die beim Festschreiben gespeicherten Dateien.
func (s *Store) Documents(id int64) (pdf, xml []byte, err error) {
	err = s.db.QueryRow("SELECT pdf, xml FROM invoices WHERE id = ? AND finalized_at IS NOT NULL", id).Scan(&pdf, &xml)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// MarkSent vermerkt den Versand per E-Mail.
// MarkSent vermerkt den Versand; ein offener Hinweis „nicht versendet“ ist damit erledigt.
func (s *Store) MarkSent(id int64) error {
	if _, err := s.db.Exec("UPDATE invoices SET sent_at = ? WHERE id = ?", nowTS(), id); err != nil {
		return err
	}
	_, err := s.db.Exec("DELETE FROM pending_sends WHERE invoice_id = ?", id)
	return err
}

// checkInvoiceCategory setzt die Standardkategorie, falls keine gewählt ist, und
// prüft, dass die Kategorie zu den Umsatzerlösen gehört.
func checkInvoiceCategory(tx *sql.Tx, inv *Invoice) error {
	if inv.Category == "" {
		tx.QueryRow(`SELECT key FROM categories WHERE position = ? AND archived = 0
			ORDER BY key = ? DESC, label LIMIT 1`, PosRevenue, PosRevenue).Scan(&inv.Category)
		return nil
	}
	var pos string
	if err := tx.QueryRow("SELECT position FROM categories WHERE key = ?", inv.Category).Scan(&pos); err != nil || pos != PosRevenue {
		return errors.New("bitte eine Kategorie für Umsatzerlöse wählen")
	}
	return nil
}
