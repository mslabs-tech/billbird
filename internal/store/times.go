package store

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Zeiterfassung: Zeiteinträge je Projekt (optional mit Aufgabe), von Hand nachgetragen oder per Stoppuhr. Eine
// laufende Stoppuhr ist ein Eintrag mit started_at (höchstens einer, Index time_entries_running). Abgerechnete
// Einträge (invoice_id) sind gesperrt; wird der Rechnungsentwurf gelöscht oder die Rechnung storniert, werden sie
// wieder abrechenbar.

type TimeEntry struct {
	ID            int64
	ProjectID     int64
	ProjectName   string
	CustName      string
	TaskID        int64
	TaskTitle     string
	Date          string
	Minutes       int64
	Note          string
	Billable      bool
	StartedAt     string // "" = abgeschlossen
	InvoiceID     int64
	InvoiceNumber string
	ExternalRef   string // ID aus einem anderen Programm (API), eindeutig
	CreatedAt     string
}

// Running meldet eine laufende Stoppuhr.
func (e *TimeEntry) Running() bool { return e.StartedAt != "" }

// Billed meldet einen abgerechneten Eintrag.
func (e *TimeEntry) Billed() bool { return e.InvoiceID > 0 }

// MaxEntryMinutes: ein Eintrag umfasst höchstens einen Tag.
const MaxEntryMinutes = 24 * 60

const timeCols = `t.id, t.project_id, p.name, COALESCE(c.name, ''), COALESCE(t.task_id, 0), COALESCE(k.title, ''), t.entry_date,
	t.minutes, t.note, t.billable, COALESCE(t.started_at, ''), COALESCE(t.invoice_id, 0), COALESCE(i.number, ''), COALESCE(t.external_ref, ''), t.created_at
	FROM time_entries t JOIN projects p ON p.id = t.project_id LEFT JOIN customers c ON c.id = p.customer_id
	LEFT JOIN project_tasks k ON k.id = t.task_id LEFT JOIN invoices i ON i.id = t.invoice_id`

func scanTime(r scanner) (*TimeEntry, error) {
	e := &TimeEntry{}
	err := r.Scan(&e.ID, &e.ProjectID, &e.ProjectName, &e.CustName, &e.TaskID, &e.TaskTitle, &e.Date, &e.Minutes, &e.Note,
		&e.Billable, &e.StartedAt, &e.InvoiceID, &e.InvoiceNumber, &e.ExternalRef, &e.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return e, err
}

func (s *Store) TimeEntry(id int64) (*TimeEntry, error) {
	return scanTime(s.db.QueryRow("SELECT "+timeCols+" WHERE t.id = ?", id))
}

// TimeFilter wählt Zeiteinträge aus; laufende Stoppuhren sind nie dabei.
type TimeFilter struct {
	ProjectID int64
	From, To  string // Datum einschließlich
	Unbilled  bool   // nur noch nicht abgerechnete
	InvoiceID int64
	Limit     int
}

func (s *Store) TimeEntries(f TimeFilter) ([]TimeEntry, error) {
	q := "SELECT " + timeCols + " WHERE t.started_at IS NULL"
	var args []any
	if f.ProjectID > 0 {
		q += " AND t.project_id = ?"
		args = append(args, f.ProjectID)
	}
	if f.From != "" {
		q += " AND t.entry_date >= ?"
		args = append(args, f.From)
	}
	if f.To != "" {
		q += " AND t.entry_date <= ?"
		args = append(args, f.To)
	}
	if f.Unbilled {
		q += " AND t.invoice_id IS NULL"
	}
	if f.InvoiceID > 0 {
		q += " AND t.invoice_id = ?"
		args = append(args, f.InvoiceID)
	}
	q += " ORDER BY t.entry_date DESC, t.id DESC"
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimeEntry
	for rows.Next() {
		e, err := scanTime(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// RunningTimer liefert die laufende Stoppuhr (nil, wenn keine läuft).
func (s *Store) RunningTimer() (*TimeEntry, error) {
	e, err := scanTime(s.db.QueryRow("SELECT " + timeCols + " WHERE t.started_at IS NOT NULL"))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return e, err
}

// checkEntryRefs prüft Projekt und Aufgabe eines Eintrags.
func checkEntryRefs(tx *sql.Tx, projectID, taskID int64) error {
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM projects WHERE id = ?", projectID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return invalidf("Bitte ein Projekt wählen.")
	}
	if taskID > 0 {
		if err := tx.QueryRow("SELECT COUNT(*) FROM project_tasks WHERE id = ? AND project_id = ?", taskID, projectID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return invalidf("Die Aufgabe gehört nicht zu diesem Projekt.")
		}
	}
	return nil
}

func checkNote(note string) error {
	if utf8.RuneCountInString(note) > 500 {
		return invalidf("Der Kommentar ist zu lang (höchstens 500 Zeichen).")
	}
	return nil
}

// SaveTimeEntry legt einen Eintrag an (ID 0) oder ändert ihn. Abgerechnete Einträge sind gesperrt. Wird eine
// laufende Stoppuhr mit Dauer gespeichert, ist sie damit beendet.
func (s *Store) SaveTimeEntry(e *TimeEntry) error {
	e.Note = strings.TrimSpace(e.Note)
	if _, err := time.Parse("2006-01-02", e.Date); err != nil {
		return invalidf("Bitte ein gültiges Datum angeben.")
	}
	switch {
	case e.Minutes <= 0:
		return invalidf("Bitte eine Dauer angeben.")
	case e.Minutes > MaxEntryMinutes:
		return invalidf("Ein Eintrag kann höchstens 24 Stunden umfassen.")
	}
	if err := checkNote(e.Note); err != nil {
		return err
	}
	e.ExternalRef = strings.TrimSpace(e.ExternalRef)
	if utf8.RuneCountInString(e.ExternalRef) > 200 {
		return invalidf("external_ref: höchstens 200 Zeichen.")
	}
	return s.withTx(func(tx *sql.Tx) error {
		if err := checkEntryRefs(tx, e.ProjectID, e.TaskID); err != nil {
			return err
		}
		now := nowTS()
		if e.ID == 0 {
			var ext any
			if e.ExternalRef != "" {
				var n int
				if err := tx.QueryRow("SELECT COUNT(*) FROM time_entries WHERE external_ref = ?", e.ExternalRef).Scan(&n); err != nil {
					return err
				}
				if n > 0 {
					return ErrDuplicateRef
				}
				ext = e.ExternalRef
			}
			res, err := tx.Exec(`INSERT INTO time_entries(project_id, task_id, entry_date, minutes, note, billable, external_ref, created_at, updated_at)
				VALUES(?,?,?,?,?,?,?,?,?)`, e.ProjectID, nullID(e.TaskID), e.Date, e.Minutes, e.Note, e.Billable, ext, now, now)
			if err != nil {
				return err
			}
			e.ID, err = res.LastInsertId()
			return err
		}
		var inv sql.NullInt64
		if err := tx.QueryRow("SELECT invoice_id FROM time_entries WHERE id = ?", e.ID).Scan(&inv); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if inv.Valid {
			return invalidf("Der Eintrag ist abgerechnet und kann nicht mehr geändert werden.")
		}
		_, err := tx.Exec(`UPDATE time_entries SET project_id=?, task_id=?, entry_date=?, minutes=?, note=?, billable=?, started_at=NULL,
			updated_at=? WHERE id=?`, e.ProjectID, nullID(e.TaskID), e.Date, e.Minutes, e.Note, e.Billable, now, e.ID)
		e.StartedAt = ""
		return err
	})
}

// ErrDuplicateRef: Zeiteintrag mit dieser external_ref gibt es schon.
var ErrDuplicateRef = errors.New("Zeiteintrag mit dieser external_ref gibt es schon")

// TimeEntryByExternalRef sucht einen Zeiteintrag über die ID aus einem anderen Programm.
func (s *Store) TimeEntryByExternalRef(ref string) (*TimeEntry, error) {
	return scanTime(s.db.QueryRow("SELECT "+timeCols+" WHERE t.external_ref = ?", strings.TrimSpace(ref)))
}

// DeleteTimeEntry löscht einen nicht abgerechneten Eintrag (auch eine laufende Stoppuhr).
func (s *Store) DeleteTimeEntry(id int64) error {
	res, err := s.db.Exec("DELETE FROM time_entries WHERE id = ? AND invoice_id IS NULL", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.TimeEntry(id); err != nil {
			return err
		}
		return invalidf("Der Eintrag ist abgerechnet und kann nicht gelöscht werden.")
	}
	return nil
}

// StartTimer startet die Stoppuhr für ein Projekt. Läuft schon eine, wird sie vorher beendet (stopped ≠ nil).
func (s *Store) StartTimer(projectID, taskID int64, note string, billable bool, now time.Time) (started, stopped *TimeEntry, err error) {
	note = strings.TrimSpace(note)
	if err := checkNote(note); err != nil {
		return nil, nil, err
	}
	err = s.withTx(func(tx *sql.Tx) error {
		if err := checkEntryRefs(tx, projectID, taskID); err != nil {
			return err
		}
		var err error
		if stopped, err = stopTimerTx(tx, now); err != nil {
			return err
		}
		ts := now.UTC().Format(time.RFC3339)
		res, err := tx.Exec(`INSERT INTO time_entries(project_id, task_id, entry_date, minutes, note, billable, started_at, created_at, updated_at)
			VALUES(?,?,?,0,?,?,?,?,?)`, projectID, nullID(taskID), now.In(Loc).Format("2006-01-02"), note, billable, ts, ts, ts)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		started, err = scanTime(tx.QueryRow("SELECT "+timeCols+" WHERE t.id = ?", id))
		return err
	})
	return started, stopped, err
}

// StopTimer beendet die laufende Stoppuhr (nil, wenn keine lief). Die Dauer wird auf volle Minuten aufgerundet
// (mindestens 1). Lief sie länger als 24 Stunden, bleibt sie stehen und muss von Hand eingetragen werden.
func (s *Store) StopTimer(now time.Time) (*TimeEntry, error) {
	var out *TimeEntry
	err := s.withTx(func(tx *sql.Tx) error {
		var err error
		out, err = stopTimerTx(tx, now)
		return err
	})
	return out, err
}

func stopTimerTx(tx *sql.Tx, now time.Time) (*TimeEntry, error) {
	var id int64
	var started string
	err := tx.QueryRow("SELECT id, started_at FROM time_entries WHERE started_at IS NOT NULL").Scan(&id, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t0, err := time.Parse(time.RFC3339, started)
	if err != nil {
		return nil, err
	}
	m := ElapsedMinutes(t0, now)
	if m > MaxEntryMinutes {
		return nil, invalidf("Die Stoppuhr läuft seit mehr als 24 Stunden – bitte die Dauer im Eintrag von Hand eintragen oder ihn löschen.")
	}
	if _, err := tx.Exec("UPDATE time_entries SET minutes = ?, started_at = NULL, updated_at = ? WHERE id = ?", m, nowTS(), id); err != nil {
		return nil, err
	}
	return scanTime(tx.QueryRow("SELECT "+timeCols+" WHERE t.id = ?", id))
}

// ElapsedMinutes ist die Dauer zwischen Start und Ende in Minuten, auf volle Minuten aufgerundet, mindestens 1.
func ElapsedMinutes(start, end time.Time) int64 {
	d := end.Sub(start)
	if d <= 0 {
		return 1
	}
	m := int64(d / time.Minute)
	if d%time.Minute != 0 {
		m++
	}
	return m
}

// ParseDuration liest eine Dauer: „1:30“ (Stunden:Minuten), „1,5“ bzw. „1.5“ (Stunden), „90m“ / „90 min“ (Minuten)
// oder „2h“. Dezimalstunden müssen volle Minuten ergeben.
func ParseDuration(s string) (int64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	bad := invalidf("Dauer „%s“ nicht verstanden – z. B. 1:30, 1,5 oder 90 min.", s)
	if s == "" {
		return 0, invalidf("Bitte eine Dauer angeben.")
	}
	if h, m, ok := strings.Cut(s, ":"); ok {
		hh, err1 := strconv.ParseInt(strings.TrimSpace(h), 10, 64)
		mm, err2 := strconv.ParseInt(strings.TrimSpace(m), 10, 64)
		if err1 != nil || err2 != nil || hh < 0 || mm < 0 || mm > 59 || len(strings.TrimSpace(m)) != 2 || hh > 24 {
			return 0, bad
		}
		return hh*60 + mm, nil
	}
	for _, suf := range []string{"minuten", "min", "m"} {
		if strings.HasSuffix(s, suf) {
			v, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(s, suf)), 10, 64)
			if err != nil || v < 0 || v > MaxEntryMinutes {
				return 0, bad
			}
			return v, nil
		}
	}
	for _, suf := range []string{"stunden", "std.", "std", "h"} {
		if strings.HasSuffix(s, suf) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suf))
			break
		}
	}
	// Dezimalstunden ganzzahlig: Stunden und bis zu vier Nachkommastellen, ×60 muss ganz aufgehen
	s = strings.Replace(s, ",", ".", 1)
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > 4 || strings.ContainsAny(whole+frac, "+-eE") {
		return 0, bad
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 24 {
		return 0, bad
	}
	var f int64
	if frac != "" {
		if f, err = strconv.ParseInt(frac, 10, 64); err != nil || f < 0 {
			return 0, bad
		}
	}
	scale := int64(math.Pow10(len(frac)))
	num := (w*scale + f) * 60 // Minuten × scale
	if num%scale != 0 {
		return 0, invalidf("%s Stunden sind keine vollen Minuten – bitte als Stunden:Minuten angeben, z. B. 1:20.", s)
	}
	return num / scale, nil
}

// FormatMinutes zeigt eine Dauer als Stunden:Minuten (z. B. 1:05, 25:30).
func FormatMinutes(m int64) string {
	sign := ""
	if m < 0 {
		sign, m = "-", -m
	}
	return fmt.Sprintf("%s%d:%02d", sign, m/60, m%60)
}

// releaseTimes macht die mit einer Rechnung abgerechneten Zeiten und weiterberechneten Belege wieder frei.
func releaseTimes(tx *sql.Tx, invoiceID int64) error {
	if _, err := tx.Exec("UPDATE time_entries SET invoice_id = NULL, updated_at = ? WHERE invoice_id = ?", nowTS(), invoiceID); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE receipts SET rebill_invoice_id = NULL WHERE rebill_invoice_id = ?", invoiceID)
	return err
}

// ---------- Abrechnen ----------

// Gruppierung beim Abrechnen.
const (
	BillPerEntry = "entry" // eine Position je Eintrag
	BillPerTask  = "task"  // eine Position je Aufgabe
	BillTotal    = "total" // eine Position für alles
)

// MaxMarkupBP: höchster Aufschlag beim Weiterberechnen (100 %).
const MaxMarkupBP = 10000

// BillRequest beschreibt, was abgerechnet wird.
type BillRequest struct {
	ProjectID  int64   // 0 = ohne Projekt (nur Belege)
	TimeIDs    []int64 // Zeiteinträge (nur mit Projekt)
	ReceiptIDs []int64 // Ausgabenbelege zum Weiterberechnen
	Group      string  // Gruppierung der Zeiten
	RateCents  int64   // Stundensatz netto
	RateBP     int64   // Umsatzsteuersatz der Positionen
	MarkupBP   int64   // Aufschlag auf weiterberechnete Belege (Basispunkte, 0–10000)
}

// RebillCents ist der Betrag, zu dem ein Beleg weiterberechnet wird: Kosten (netto; als Kleinunternehmer brutto,
// da ohne Vorsteuerabzug) plus Aufschlag, kaufmännisch auf Cent gerundet.
func RebillCents(r *Receipt, smallBusiness bool, markupBP int64) int64 {
	cost := r.NetCents
	if smallBusiness {
		cost = r.GrossCents
	}
	return cost + roundHalfUp(cost*markupBP, 10000)
}

func roundHalfUp(num, den int64) int64 {
	if num < 0 {
		return -((-num + den/2) / den)
	}
	return (num + den/2) / den
}

// BillTimes erstellt aus abrechenbaren, noch nicht abgerechneten Einträgen eines Projekts einen Rechnungsentwurf
// (Kurzform von Bill ohne Belege).
func (s *Store) BillTimes(projectID int64, ids []int64, group string, rateCents, rateBP int64, base *Invoice) (*Invoice, error) {
	return s.Bill(BillRequest{ProjectID: projectID, TimeIDs: ids, Group: group, RateCents: rateCents, RateBP: rateBP}, base)
}

// Bill erstellt einen Rechnungsentwurf aus Zeiten eines Projekts und/oder weiterberechneten Ausgabenbelegen.
// base enthält Kopf und Texte (Kunde, Steuerart …). Zeiten: Positionen in Stunden (Tausendstel, aus den Minuten
// nach Abrechnungstakt) zum Stundensatz. Belege: je Beleg eine Position zu RebillCents. Einträge und Belege sind
// danach mit dem Entwurf verknüpft; gleichzeitiges Abrechnen derselben schlägt fehl.
func (s *Store) Bill(req BillRequest, base *Invoice) (*Invoice, error) {
	switch {
	case len(req.TimeIDs) == 0 && len(req.ReceiptIDs) == 0:
		return nil, invalidf("Bitte mindestens einen Zeiteintrag oder Beleg auswählen.")
	case len(req.TimeIDs) > 0 && req.RateCents <= 0:
		return nil, invalidf("Bitte einen Stundensatz angeben.")
	case len(req.TimeIDs) > 0 && req.Group != BillPerEntry && req.Group != BillPerTask && req.Group != BillTotal:
		return nil, invalidf("unbekannte Gruppierung")
	case len(req.TimeIDs) > 0 && req.ProjectID == 0:
		return nil, invalidf("Zeiten nur mit Projekt abrechnen.")
	case req.MarkupBP < 0 || req.MarkupBP > MaxMarkupBP:
		return nil, invalidf("Aufschlag: 0 bis 100 %%.")
	}
	var p *Project
	if req.ProjectID > 0 {
		var err error
		if p, err = s.Project(req.ProjectID); err != nil {
			return nil, err
		}
	}
	err := s.withTx(func(tx *sql.Tx) error {
		var entries []TimeEntry
		for _, id := range req.TimeIDs {
			e, err := scanTime(tx.QueryRow("SELECT "+timeCols+" WHERE t.id = ?", id))
			if err != nil {
				return err
			}
			switch {
			case e.ProjectID != req.ProjectID:
				return invalidf("Ein Eintrag gehört zu einem anderen Projekt.")
			case e.Running():
				return invalidf("Eine laufende Stoppuhr kann nicht abgerechnet werden – bitte erst beenden.")
			case e.Billed():
				return invalidf("Der Eintrag vom %s ist schon abgerechnet (%s).", germanDate(e.Date), e.InvoiceNumber)
			case !e.Billable:
				return invalidf("Der Eintrag vom %s ist als nicht abrechenbar markiert.", germanDate(e.Date))
			}
			entries = append(entries, *e)
		}
		var receipts []Receipt
		for _, id := range req.ReceiptIDs {
			r, err := scanReceipt(tx.QueryRow("SELECT "+receiptCols+" FROM receipts r WHERE r.id = ?", id))
			if err != nil {
				return err
			}
			var rp int64
			tx.QueryRow("SELECT project_id FROM project_docs WHERE kind = 'receipt' AND doc_id = ?", id).Scan(&rp)
			switch {
			case r.Kind != "expense":
				return invalidf("Nur Ausgabenbelege lassen sich weiterberechnen.")
			case r.RebillInvoiceID > 0:
				return invalidf("Beleg %s ist schon weiterberechnet (%s).", r.Number, orDraft(r.RebillNumber))
			case req.ProjectID > 0 && rp != req.ProjectID:
				return invalidf("Beleg %s gehört nicht zu diesem Projekt.", r.Number)
			case r.GrossCents <= 0:
				return invalidf("Beleg %s hat keinen Betrag.", r.Number)
			}
			receipts = append(receipts, *r)
		}
		sort.Slice(entries, func(a, b int) bool {
			if entries[a].Date != entries[b].Date {
				return entries[a].Date < entries[b].Date
			}
			return entries[a].ID < entries[b].ID
		})
		sort.Slice(receipts, func(a, b int) bool {
			if receipts[a].Date != receipts[b].Date {
				return receipts[a].Date < receipts[b].Date
			}
			return receipts[a].ID < receipts[b].ID
		})
		base.Items = nil
		var dates []string
		if len(entries) > 0 {
			base.Items = timeItems(p, entries, req.Group, req.RateCents, req.RateBP)
			dates = append(dates, entries[0].Date, entries[len(entries)-1].Date)
		}
		for _, r := range receipts {
			base.Items = append(base.Items, Item{Description: rebillText(&r), QtyMilli: 1000,
				PriceCents: RebillCents(&r, base.SmallBusiness, req.MarkupBP), RateBP: req.RateBP})
		}
		// Leistungszeitraum aus den Zeiten (Belege allein: kein Zeitraum, gilt dann das Rechnungsdatum)
		if len(dates) > 0 {
			base.ServiceFrom, base.ServiceTo = dates[0], dates[1]
			if base.ServiceFrom == base.ServiceTo {
				base.ServiceTo = ""
			}
		}
		if err := insertInvoice(tx, base); err != nil {
			return err
		}
		if req.ProjectID > 0 {
			if err := setDocProject(tx, "invoice", base.ID, req.ProjectID); err != nil {
				return err
			}
		}
		for _, e := range entries {
			res, err := tx.Exec("UPDATE time_entries SET invoice_id = ?, updated_at = ? WHERE id = ? AND invoice_id IS NULL AND started_at IS NULL",
				base.ID, nowTS(), e.ID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return invalidf("Ein Eintrag wurde gerade anderweitig abgerechnet – bitte erneut versuchen.")
			}
		}
		for _, r := range receipts {
			res, err := tx.Exec("UPDATE receipts SET rebill_invoice_id = ? WHERE id = ? AND rebill_invoice_id IS NULL", base.ID, r.ID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return invalidf("Ein Beleg wurde gerade anderweitig weiterberechnet – bitte erneut versuchen.")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return base, nil
}

func orDraft(number string) string {
	if number == "" {
		return "Entwurf"
	}
	return number
}

// rebillText ist der Positionstext eines weiterberechneten Belegs.
func rebillText(r *Receipt) string {
	t := "Auslage " + germanDate(r.Date)
	if r.Supplier != "" {
		t += ": " + r.Supplier
	}
	if r.Description != "" {
		t += " – " + r.Description
	}
	if r.ExternalNo != "" {
		t += " (Beleg " + r.ExternalNo + ")"
	}
	return t
}

// RebillableReceipts sind die noch nicht weiterberechneten Ausgabenbelege eines Projekts.
func (s *Store) RebillableReceipts(projectID int64) ([]Receipt, error) {
	list, err := s.Receipts(ReceiptFilter{ProjectID: projectID, Kind: "expense", Limit: -1})
	if err != nil {
		return nil, err
	}
	var out []Receipt
	for _, r := range list {
		if r.RebillInvoiceID == 0 && r.GrossCents > 0 {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		return out[a].Date < out[b].Date || (out[a].Date == out[b].Date && out[a].ID < out[b].ID)
	})
	return out, nil
}

// TimesOfInvoice sind die mit einer Rechnung abgerechneten Zeiten (älteste zuerst).
func (s *Store) TimesOfInvoice(invoiceID int64) ([]TimeEntry, error) {
	return timesOfInvoice(s.db, invoiceID)
}

func timesOfInvoice(q querier, invoiceID int64) ([]TimeEntry, error) {
	rows, err := q.Query("SELECT "+timeCols+" WHERE t.invoice_id = ? ORDER BY t.entry_date, t.id", invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimeEntry
	for rows.Next() {
		e, err := scanTime(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// timeItems baut die Rechnungspositionen. Jeder Eintrag wird auf den Takt aufgerundet, dann summiert.
func timeItems(p *Project, entries []TimeEntry, group string, rateCents, rateBP int64) []Item {
	item := func(desc string, minutes int64) Item {
		return Item{Description: desc, QtyMilli: HoursMilli(minutes), Unit: "Std.", PriceCents: rateCents, RateBP: rateBP}
	}
	period := func(es []TimeEntry) string {
		from, to := es[0].Date, es[len(es)-1].Date
		if from == to {
			return germanDate(from)
		}
		return germanDate(from) + " – " + germanDate(to)
	}
	var items []Item
	switch group {
	case BillPerEntry:
		for _, e := range entries {
			desc := germanDate(e.Date)
			if e.TaskTitle != "" {
				desc += " · " + e.TaskTitle
			}
			if e.Note != "" {
				desc += ": " + e.Note
			}
			items = append(items, item(desc, RoundUpMinutes(e.Minutes, p.IncrementMinutes)))
		}
	case BillPerTask:
		type grp struct {
			title   string
			entries []TimeEntry
			minutes int64
		}
		var order []int64
		groups := map[int64]*grp{}
		for _, e := range entries {
			g := groups[e.TaskID]
			if g == nil {
				title := e.TaskTitle
				if title == "" {
					title = "Weitere Leistungen"
				}
				g = &grp{title: title}
				groups[e.TaskID] = g
				order = append(order, e.TaskID)
			}
			g.entries = append(g.entries, e)
			g.minutes += RoundUpMinutes(e.Minutes, p.IncrementMinutes)
		}
		for _, id := range order {
			g := groups[id]
			items = append(items, item(fmt.Sprintf("%s – %s (%s)", p.Name, g.title, period(g.entries)), g.minutes))
		}
	default:
		var sum int64
		for _, e := range entries {
			sum += RoundUpMinutes(e.Minutes, p.IncrementMinutes)
		}
		items = append(items, item(fmt.Sprintf("%s – Leistungen %s", p.Name, period(entries)), sum))
	}
	return items
}

// ---------- Wochenbericht ----------

// WeekReport sind die Zeiten einer Kalenderwoche (Montag bis Sonntag) je Projekt und Tag.
type WeekReport struct {
	Year, Week int
	Days       [7]string // Datum Montag … Sonntag
	Rows       []WeekRow
	DayTotals  [7]int64
	Total      int64
	Billable   int64
	Entries    []TimeEntry
}

type WeekRow struct {
	ProjectID   int64
	ProjectName string
	CustName    string
	Days        [7]int64
	Total       int64
}

// ISOWeekStart liefert den Montag der ISO-Kalenderwoche (Woche 1 enthält den 4. Januar).
func ISOWeekStart(year, week int) time.Time {
	jan4 := time.Date(year, 1, 4, 12, 0, 0, 0, Loc)
	wd := int(jan4.Weekday()+6) % 7 // Montag = 0
	return jan4.AddDate(0, 0, -wd+(week-1)*7)
}

// WeeksInYear ist die Zahl der ISO-Wochen eines Jahres (52 oder 53).
func WeeksInYear(year int) int {
	_, w := time.Date(year, 12, 28, 12, 0, 0, 0, Loc).ISOWeek()
	return w
}

// Week rechnet den Wochenbericht.
func (s *Store) Week(year, week int) (*WeekReport, error) {
	if week < 1 || week > WeeksInYear(year) || year < 2000 || year > 2100 {
		return nil, invalidf("Kalenderwoche gibt es nicht.")
	}
	r := &WeekReport{Year: year, Week: week}
	mon := ISOWeekStart(year, week)
	for d := 0; d < 7; d++ {
		r.Days[d] = mon.AddDate(0, 0, d).Format("2006-01-02")
	}
	entries, err := s.TimeEntries(TimeFilter{From: r.Days[0], To: r.Days[6]})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(entries, func(a, b int) bool {
		if entries[a].Date != entries[b].Date {
			return entries[a].Date < entries[b].Date
		}
		return entries[a].ID < entries[b].ID
	})
	r.Entries = entries
	rows := map[int64]*WeekRow{}
	for _, e := range entries {
		d := 0
		for d < 7 && r.Days[d] != e.Date {
			d++
		}
		row := rows[e.ProjectID]
		if row == nil {
			row = &WeekRow{ProjectID: e.ProjectID, ProjectName: e.ProjectName, CustName: e.CustName}
			rows[e.ProjectID] = row
		}
		row.Days[d] += e.Minutes
		row.Total += e.Minutes
		r.DayTotals[d] += e.Minutes
		r.Total += e.Minutes
		if e.Billable {
			r.Billable += e.Minutes
		}
	}
	for _, row := range rows {
		r.Rows = append(r.Rows, *row)
	}
	sort.Slice(r.Rows, func(a, b int) bool {
		return strings.ToLower(r.Rows[a].ProjectName) < strings.ToLower(r.Rows[b].ProjectName)
	})
	return r, nil
}

// ---------- Stundennachweis ----------

// Timesheet sind die Angaben für den Stundennachweis einer Rechnung.
type Timesheet struct {
	Invoice          *Invoice
	ProjectName      string
	IncrementMinutes int
	Entries          []TimeEntry // älteste zuerst
	Minutes          int64       // erfasst
	BilledMinutes    int64       // nach Abrechnungstakt
}

// TimesheetRenderer erzeugt das PDF eines Stundennachweises (draft = Vorschau mit Wasserzeichen).
type TimesheetRenderer func(ts *Timesheet, seller Settings, draft bool) ([]byte, error)

// SetTimesheetRenderer legt fest, womit beim Festschreiben der Stundennachweis erzeugt wird.
func (s *Store) SetTimesheetRenderer(r TimesheetRenderer) { s.timesheet = r }

func buildTimesheet(q querier, inv *Invoice) (*Timesheet, error) {
	entries, err := timesOfInvoice(q, inv.ID)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	ts := &Timesheet{Invoice: inv, Entries: entries, ProjectName: entries[0].ProjectName, IncrementMinutes: 1}
	if err := q.QueryRow("SELECT increment_minutes FROM projects WHERE id = ?", entries[0].ProjectID).Scan(&ts.IncrementMinutes); err != nil {
		return nil, err
	}
	for _, e := range entries {
		ts.Minutes += e.Minutes
		ts.BilledMinutes += RoundUpMinutes(e.Minutes, ts.IncrementMinutes)
	}
	return ts, nil
}

// Timesheet liefert die Angaben für den Stundennachweis (nil, wenn keine Zeiten mit der Rechnung abgerechnet sind).
func (s *Store) Timesheet(invoiceID int64) (*Timesheet, error) {
	inv, err := s.Invoice(invoiceID)
	if err != nil {
		return nil, err
	}
	return buildTimesheet(s.db, inv)
}

// storeTimesheet erzeugt beim Festschreiben den Stundennachweis und speichert ihn unveränderlich.
func (s *Store) storeTimesheet(tx *sql.Tx, inv *Invoice) error {
	if s.timesheet == nil {
		return nil
	}
	ts, err := buildTimesheet(tx, inv)
	if err != nil || ts == nil {
		return err
	}
	seller, err := loadDocumentSettings(tx)
	if err != nil {
		return err
	}
	pdf, err := s.timesheet(ts, seller, false)
	if err != nil {
		return fmt.Errorf("Stundennachweis: %w", err)
	}
	_, err = tx.Exec("INSERT INTO invoice_timesheets(invoice_id, pdf, created_at) VALUES(?,?,?)", inv.ID, pdf, nowTS())
	return err
}

// TimesheetPDF liefert den gespeicherten Stundennachweis einer festgeschriebenen Rechnung (ErrNotFound = keiner).
func (s *Store) TimesheetPDF(invoiceID int64) ([]byte, error) {
	var pdf []byte
	err := s.db.QueryRow("SELECT pdf FROM invoice_timesheets WHERE invoice_id = ?", invoiceID).Scan(&pdf)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return pdf, err
}

// HasTimesheet meldet, ob es zu einer Rechnung einen Stundennachweis gibt (gespeichert oder, beim Entwurf,
// abgerechnete Zeiten für die Vorschau).
func (s *Store) HasTimesheet(invoiceID int64) bool {
	var n int
	s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM invoice_timesheets WHERE invoice_id = ?)
		+ (SELECT COUNT(*) FROM time_entries t JOIN invoices i ON i.id = t.invoice_id WHERE t.invoice_id = ? AND i.finalized_at IS NULL)`,
		invoiceID, invoiceID).Scan(&n)
	return n > 0
}

// ---------- Monats- und Jahresbericht ----------

// PeriodRow sind die Summen eines Projekts in einem Zeitraum (Minuten wie erfasst).
type PeriodRow struct {
	ProjectID   int64
	ProjectName string
	CustName    string
	Months      [12]int64 // nur Jahresbericht: je Monat
	Minutes     int64     // alle
	Billable    int64     // abrechenbar
	Billed      int64     // davon abgerechnet (Entwurf oder festgeschrieben)
	Unbilled    int64     // abrechenbar, noch nicht abgerechnet
}

// PeriodReport sind die Zeiten eines Jahres oder Monats je Projekt.
type PeriodReport struct {
	Year, Month int    // Month 0 = ganzes Jahr
	From, To    string // Zeitraum (einschließlich)
	Rows        []PeriodRow
	Sum         PeriodRow // Summen über alle Projekte (Months = Monatssummen)
}

// TimeReport rechnet den Bericht für ein Jahr (month 0) oder einen Monat. Laufende Stoppuhren zählen nicht.
func (s *Store) TimeReport(year, month int) (*PeriodReport, error) {
	if year < 2000 || year > 2100 || month < 0 || month > 12 {
		return nil, invalidf("Zeitraum gibt es nicht.")
	}
	r := &PeriodReport{Year: year, Month: month}
	from := time.Date(year, time.Month(max(month, 1)), 1, 12, 0, 0, 0, Loc)
	to := from.AddDate(1, 0, -1)
	if month > 0 {
		to = from.AddDate(0, 1, -1)
	}
	r.From, r.To = from.Format("2006-01-02"), to.Format("2006-01-02")
	entries, err := s.TimeEntries(TimeFilter{From: r.From, To: r.To})
	if err != nil {
		return nil, err
	}
	rows := map[int64]*PeriodRow{}
	add := func(row *PeriodRow, e *TimeEntry, m int) {
		row.Months[m] += e.Minutes
		row.Minutes += e.Minutes
		if e.Billable {
			row.Billable += e.Minutes
			if e.Billed() {
				row.Billed += e.Minutes
			} else {
				row.Unbilled += e.Minutes
			}
		}
	}
	for i := range entries {
		e := &entries[i]
		m, _ := strconv.Atoi(e.Date[5:7])
		row := rows[e.ProjectID]
		if row == nil {
			row = &PeriodRow{ProjectID: e.ProjectID, ProjectName: e.ProjectName, CustName: e.CustName}
			rows[e.ProjectID] = row
		}
		add(row, e, m-1)
		add(&r.Sum, e, m-1)
	}
	for _, row := range rows {
		r.Rows = append(r.Rows, *row)
	}
	sort.Slice(r.Rows, func(a, b int) bool {
		return strings.ToLower(r.Rows[a].ProjectName) < strings.ToLower(r.Rows[b].ProjectName)
	})
	return r, nil
}
