package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"billbird/internal/money"
)

// Mahnwesen: Stufe 0 ist die Zahlungserinnerung, 1–3 sind die Mahnungen. Jedes Schreiben wird beim
// Erstellen einmal als PDF erzeugt und unveränderlich gespeichert (Trigger dunnings_immutable).

// DunningLevels benennt die Stufen.
var DunningLevels = [4]string{"Zahlungserinnerung", "1. Mahnung", "2. Mahnung", "3. Mahnung"}

// MaxDunningLevel ist die letzte Stufe; danach bleibt nur das gerichtliche Mahnverfahren oder Inkasso.
const MaxDunningLevel = 3

// DunningLevelName liefert den Namen einer Stufe.
func DunningLevelName(level int) string {
	if level < 0 || level > MaxDunningLevel {
		return ""
	}
	return DunningLevels[level]
}

type Dunning struct {
	ID              int64
	InvoiceID       int64
	Level           int
	IssueDate       string // Datum des Schreibens
	DueDate         string // neue Zahlungsfrist
	OpenCents       int64  // offener Rechnungsbetrag beim Erstellen
	FeeCents        int64  // Mahngebühr dieser Stufe
	FeesBeforeCents int64  // Mahngebühren früherer Stufen
	Text            string
	SentAt          string
	CreatedAt       string
}

// Name ist die Bezeichnung der Stufe.
func (d *Dunning) Name() string { return DunningLevelName(d.Level) }

// FeesCents sind alle bis hierher angefallenen Mahngebühren.
func (d *Dunning) FeesCents() int64 { return d.FeesBeforeCents + d.FeeCents }

// TotalCents ist der angemahnte Gesamtbetrag: offene Rechnung plus Mahngebühren.
func (d *Dunning) TotalCents() int64 { return d.OpenCents + d.FeesCents() }

// DunningRenderer erzeugt das PDF eines Mahnschreibens.
type DunningRenderer func(d *Dunning, inv *Invoice, seller Settings) ([]byte, error)

// ReplaceDunning füllt die Platzhalter eines Mahntextes: {stufe}, {nummer}, {datum}, {faellig},
// {betrag} (Rechnungsbetrag), {offen}, {gebuehr} (alle Mahngebühren), {gesamt}, {frist}.
func ReplaceDunning(text string, d *Dunning, inv *Invoice) string {
	return strings.NewReplacer(
		"{stufe}", d.Name(),
		"{nummer}", inv.Number,
		"{datum}", germanDate(inv.IssueDate),
		"{faellig}", germanDate(inv.DueDate),
		"{betrag}", money.EUR(inv.GrossCents),
		"{offen}", money.EUR(d.OpenCents),
		"{gebuehr}", money.EUR(d.FeesCents()),
		"{gesamt}", money.EUR(d.TotalCents()),
		"{frist}", germanDate(d.DueDate),
	).Replace(text)
}

const dunningCols = `id, invoice_id, level, issue_date, due_date, open_cents, fee_cents, fees_before_cents, text,
	COALESCE(sent_at,''), created_at`

func scanDunning(r scanner) (*Dunning, error) {
	d := &Dunning{}
	err := r.Scan(&d.ID, &d.InvoiceID, &d.Level, &d.IssueDate, &d.DueDate, &d.OpenCents, &d.FeeCents, &d.FeesBeforeCents,
		&d.Text, &d.SentAt, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

func dunningsOf(q querier, invoiceID int64) ([]Dunning, error) {
	rows, err := q.Query("SELECT "+dunningCols+" FROM dunnings WHERE invoice_id = ? ORDER BY level", invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Dunning
	for rows.Next() {
		d, err := scanDunning(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// Dunnings liefert die Mahnschreiben einer Rechnung, nach Stufe.
func (s *Store) Dunnings(invoiceID int64) ([]Dunning, error) { return dunningsOf(s.db, invoiceID) }

func (s *Store) Dunning(id int64) (*Dunning, error) {
	return scanDunning(s.db.QueryRow("SELECT "+dunningCols+" FROM dunnings WHERE id = ?", id))
}

// DunningPDF liefert das gespeicherte PDF.
func (s *Store) DunningPDF(id int64) ([]byte, error) {
	var pdf []byte
	err := s.db.QueryRow("SELECT pdf FROM dunnings WHERE id = ?", id).Scan(&pdf)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return pdf, err
}

// MarkDunningSent vermerkt den Versand (das einzige, was sich an einer Mahnung noch ändert).
func (s *Store) MarkDunningSent(id int64) error {
	_, err := s.db.Exec("UPDATE dunnings SET sent_at = ? WHERE id = ?", nowTS(), id)
	return err
}

// NextDunningLevel ist die nächste mögliche Stufe nach den vorhandenen Schreiben (-1 = keine mehr).
func NextDunningLevel(ds []Dunning) int {
	next := 0
	for _, d := range ds {
		if d.Level >= next {
			next = d.Level + 1
		}
	}
	if next > MaxDunningLevel {
		return -1
	}
	return next
}

// CreateDunning erstellt ein Mahnschreiben der Stufe level zum Datum issueDate. Möglich nur für
// festgeschriebene, offene Rechnungen (keine Stornos), deren Fälligkeit vor issueDate liegt, und nur
// in aufsteigender Stufe (Stufen dürfen übersprungen werden, z. B. direkt die 1. Mahnung).
// Gebühr, Frist und Text kommen aus den Einstellungen und werden mit dem PDF festgehalten.
func (s *Store) CreateDunning(invoiceID int64, level int, issueDate string, render DunningRenderer) (*Dunning, error) {
	if level < 0 || level > MaxDunningLevel {
		return nil, invalidf("Unbekannte Mahnstufe.")
	}
	issue, err := time.ParseInLocation("2006-01-02", issueDate, Loc)
	if err != nil {
		return nil, invalidf("Datum des Schreibens ist ungültig.")
	}
	var out *Dunning
	err = s.withTx(func(tx *sql.Tx) error {
		inv, err := getInvoice(tx, invoiceID)
		if err != nil {
			return err
		}
		switch {
		case inv.IsDraft():
			return invalidf("Entwürfe können nicht gemahnt werden.")
		case inv.Kind != "invoice":
			return invalidf("Nur Rechnungen können gemahnt werden.")
		case inv.Status != "open" || inv.OpenCents() <= 0:
			return invalidf("Die Rechnung ist nicht mehr offen.")
		case inv.DueDate == "" || issueDate <= inv.DueDate:
			return invalidf("Die Rechnung ist am %s noch nicht überfällig (fällig am %s).", germanDate(issueDate), germanDate(inv.DueDate))
		}
		prev, err := dunningsOf(tx, invoiceID)
		if err != nil {
			return err
		}
		var fees int64
		for _, d := range prev {
			if d.Level >= level {
				return invalidf("Es gibt schon eine %s; die nächste Stufe muss höher sein.", d.Name())
			}
			if issueDate < d.IssueDate {
				return invalidf("Das Datum liegt vor der %s vom %s.", d.Name(), germanDate(d.IssueDate))
			}
			fees += d.FeeCents
		}
		set, err := loadDocumentSettings(tx)
		if err != nil {
			return err
		}
		fee := set.DunningFees[level]
		if fee < 0 {
			return invalidf("Mahngebühr darf nicht negativ sein.")
		}
		d := &Dunning{InvoiceID: inv.ID, Level: level, IssueDate: issueDate,
			DueDate:   issue.AddDate(0, 0, set.DunningDays).Format("2006-01-02"),
			OpenCents: inv.OpenCents(), FeeCents: fee, FeesBeforeCents: fees, CreatedAt: nowTS()}
		d.Text = ReplaceDunning(set.DunningTexts[level], d, inv)
		pdf, err := render(d, inv, set)
		if err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO dunnings(invoice_id, level, issue_date, due_date, open_cents, fee_cents, fees_before_cents,
			text, pdf, created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			d.InvoiceID, d.Level, d.IssueDate, d.DueDate, d.OpenCents, d.FeeCents, d.FeesBeforeCents, d.Text, pdf, d.CreatedAt)
		if err != nil {
			return err
		}
		d.ID, err = res.LastInsertId()
		out = d
		return err
	})
	return out, err
}

// OverdueItem ist eine überfällige Rechnung mit ihrem Mahnstand.
type OverdueItem struct {
	Invoice
	DaysOverdue int
	Last        *Dunning // letztes Schreiben oder nil
	NextLevel   int      // nächste Stufe, -1 = alle Stufen ausgeschöpft
	Due         bool     // nächster Schritt ist fällig (noch nie gemahnt bzw. Frist des letzten Schreibens abgelaufen)
	Suggest     bool     // nächster Schritt wird vorgeschlagen: fällig und Wartezeit (DunningWaitDays) verstrichen
	SuggestFrom string   // ab diesem Tag vorgeschlagen
}

// NextName benennt den nächsten Schritt.
func (o *OverdueItem) NextName() string { return DunningLevelName(o.NextLevel) }

// Overdue liefert alle offenen Rechnungen, die am Tag today überfällig sind, älteste Fälligkeit zuerst.
func (s *Store) Overdue(today string) ([]OverdueItem, error) {
	t, err := time.ParseInLocation("2006-01-02", today, Loc)
	if err != nil {
		return nil, invalidf("Datum ist ungültig.")
	}
	rows, err := s.db.Query("SELECT "+invoiceCols+invoiceFrom+`WHERE i.finalized_at IS NOT NULL AND i.kind = 'invoice'
		AND i.status = 'open' AND i.due_date <> '' AND i.due_date < ? ORDER BY i.due_date, i.id`, today)
	if err != nil {
		return nil, err
	}
	var out []OverdueItem
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if inv.OpenCents() > 0 {
			out = append(out, OverdueItem{Invoice: *inv})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	set, err := s.Settings()
	if err != nil {
		return nil, err
	}
	for k := range out {
		o := &out[k]
		if due, err := time.ParseInLocation("2006-01-02", o.DueDate, Loc); err == nil {
			o.DaysOverdue = int(t.Sub(due).Hours()/24 + 0.5)
		}
		ds, err := s.Dunnings(o.ID)
		if err != nil {
			return nil, err
		}
		o.NextLevel = NextDunningLevel(ds)
		if len(ds) > 0 {
			last := ds[len(ds)-1]
			o.Last = &last
			o.Due = o.NextLevel >= 0 && last.DueDate < today
		} else {
			o.Due = true
		}
		// Vorschlag erst nach der Wartezeit: ab Fälligkeit bzw. Fristende + Wartezeit + 1 Tag
		base := o.DueDate
		if o.Last != nil {
			base = o.Last.DueDate
		}
		if b, err := time.ParseInLocation("2006-01-02", base, Loc); err == nil && o.NextLevel >= 0 {
			o.SuggestFrom = b.AddDate(0, 0, set.DunningWaitDays+1).Format("2006-01-02")
			o.Suggest = o.Due && o.SuggestFrom <= today
		}
	}
	return out, nil
}
