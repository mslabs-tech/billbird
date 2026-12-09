package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Projekte bündeln Rechnungen, Angebote, Belege, Aufgaben und erfasste Zeiten. Die Zuordnung von Dokumenten
// (project_docs) ist reine Auswertung und ändert keinen Beleg; festgeschriebene Rechnungen bleiben unberührt.

// Status von Projekten.
var ProjectStatuses = map[string]string{"active": "aktiv", "paused": "pausiert", "done": "abgeschlossen"}

// Abrechnungstakte in Minuten (je Zeiteintrag aufgerundet).
var Increments = []int{1, 5, 6, 10, 15, 30, 60}

type Project struct {
	ID               int64
	Name             string
	CustomerID       int64
	CustName         string
	Status           string
	Description      string
	HourlyRateCents  int64
	BudgetCents      int64
	BudgetMinutes    int64
	IncrementMinutes int
	CreatedAt        string
	UpdatedAt        string

	// Summen der abgeschlossenen Zeiteinträge (ohne laufende Stoppuhr)
	Minutes         int64 // alle erfassten Minuten
	UnbilledMinutes int64 // abrechenbar und noch nicht abgerechnet (erfasst, ohne Takt)
}

// StatusLabel benennt den Status.
func (p *Project) StatusLabel() string { return ProjectStatuses[p.Status] }

const projectCols = `p.id, p.name, COALESCE(p.customer_id, 0), COALESCE(c.name, ''), p.status, p.description, p.hourly_rate_cents,
	p.budget_cents, p.budget_minutes, p.increment_minutes, p.created_at, p.updated_at,
	COALESCE((SELECT SUM(t.minutes) FROM time_entries t WHERE t.project_id = p.id AND t.started_at IS NULL), 0),
	COALESCE((SELECT SUM(t.minutes) FROM time_entries t WHERE t.project_id = p.id AND t.started_at IS NULL AND t.billable = 1 AND t.invoice_id IS NULL), 0)
	FROM projects p LEFT JOIN customers c ON c.id = p.customer_id`

func scanProject(r scanner) (*Project, error) {
	p := &Project{}
	err := r.Scan(&p.ID, &p.Name, &p.CustomerID, &p.CustName, &p.Status, &p.Description, &p.HourlyRateCents,
		&p.BudgetCents, &p.BudgetMinutes, &p.IncrementMinutes, &p.CreatedAt, &p.UpdatedAt, &p.Minutes, &p.UnbilledMinutes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (s *Store) Project(id int64) (*Project, error) {
	return scanProject(s.db.QueryRow("SELECT "+projectCols+" WHERE p.id = ?", id))
}

// ProjectFilter wählt Projekte aus: Status "" = aktive und pausierte, "all" = alle.
type ProjectFilter struct {
	Status     string
	CustomerID int64
	Q          string // sucht in Name, Kunde, Beschreibung und Aufgaben
	Limit      int
}

func (s *Store) Projects(f ProjectFilter) ([]Project, error) {
	q := "SELECT " + projectCols + " WHERE 1=1"
	var args []any
	switch f.Status {
	case "":
		q += " AND p.status IN ('active','paused')"
	case "all":
	default:
		q += " AND p.status = ?"
		args = append(args, f.Status)
	}
	if f.CustomerID > 0 {
		q += " AND p.customer_id = ?"
		args = append(args, f.CustomerID)
	}
	if t := strings.TrimSpace(f.Q); t != "" {
		cond, a := textMatch(t, "", "p.name", "COALESCE(c.name, '')", "p.description")
		q += " AND (" + cond + " OR p.id IN (SELECT k.project_id FROM project_tasks k WHERE k.title LIKE ? ESCAPE '\\'))"
		args = append(append(args, a...), likeArg(t))
	}
	q += " ORDER BY CASE p.status WHEN 'active' THEN 0 WHEN 'paused' THEN 1 ELSE 2 END, p.name COLLATE NOCASE"
	if f.Limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// SaveProject legt ein Projekt an (ID 0) oder ändert es.
func (s *Store) SaveProject(p *Project) error {
	p.Name = strings.TrimSpace(p.Name)
	switch {
	case p.Name == "":
		return invalidf("Bitte einen Projektnamen angeben.")
	case utf8.RuneCountInString(p.Name) > 120:
		return invalidf("Der Projektname ist zu lang (höchstens 120 Zeichen).")
	case ProjectStatuses[p.Status] == "":
		return invalidf("unbekannter Status")
	case p.HourlyRateCents < 0 || p.HourlyRateCents > 100000000:
		return invalidf("Stundensatz: 0 bis 1.000.000,00 €.")
	case p.BudgetCents < 0 || p.BudgetCents > 99999999999:
		return invalidf("Budget: höchstens 999.999.999,99 €.")
	case p.BudgetMinutes < 0 || p.BudgetMinutes > 60*100000:
		return invalidf("Stundenbudget: höchstens 100.000 Stunden.")
	case !validIncrement(p.IncrementMinutes):
		return invalidf("Abrechnungstakt: 1, 5, 6, 10, 15, 30 oder 60 Minuten.")
	case utf8.RuneCountInString(p.Description) > 5000:
		return invalidf("Die Beschreibung ist zu lang (höchstens 5000 Zeichen).")
	}
	return s.withTx(func(tx *sql.Tx) error {
		if p.CustomerID > 0 {
			var n int
			if err := tx.QueryRow("SELECT COUNT(*) FROM customers WHERE id = ?", p.CustomerID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return invalidf("Kunde nicht gefunden.")
			}
		}
		now := nowTS()
		if p.ID == 0 {
			res, err := tx.Exec(`INSERT INTO projects(name, customer_id, status, description, hourly_rate_cents, budget_cents, budget_minutes,
				increment_minutes, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
				p.Name, nullID(p.CustomerID), p.Status, p.Description, p.HourlyRateCents, p.BudgetCents, p.BudgetMinutes, p.IncrementMinutes, now, now)
			if err != nil {
				return err
			}
			p.ID, err = res.LastInsertId()
			return err
		}
		res, err := tx.Exec(`UPDATE projects SET name=?, customer_id=?, status=?, description=?, hourly_rate_cents=?, budget_cents=?,
			budget_minutes=?, increment_minutes=?, updated_at=? WHERE id=?`,
			p.Name, nullID(p.CustomerID), p.Status, p.Description, p.HourlyRateCents, p.BudgetCents, p.BudgetMinutes, p.IncrementMinutes, now, p.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func validIncrement(m int) bool {
	for _, v := range Increments {
		if v == m {
			return true
		}
	}
	return false
}

// DeleteProject löscht ein leeres Projekt (ohne Zeiten und Dokumente) samt Aufgaben.
func (s *Store) DeleteProject(id int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		var times, docs int
		if err := tx.QueryRow("SELECT COUNT(*) FROM time_entries WHERE project_id = ?", id).Scan(&times); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT COUNT(*) FROM project_docs WHERE project_id = ?", id).Scan(&docs); err != nil {
			return err
		}
		if times > 0 || docs > 0 {
			return invalidf("Zum Projekt gibt es %d Zeiteintrag/-einträge und %d Dokument(e) – bitte auf „abgeschlossen“ setzen statt löschen.", times, docs)
		}
		if _, err := tx.Exec("DELETE FROM project_tasks WHERE project_id = ?", id); err != nil {
			return err
		}
		res, err := tx.Exec("DELETE FROM projects WHERE id = ?", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ---------- Dokumente ----------

// Arten zuordenbarer Dokumente.
var projectDocKinds = map[string]bool{"invoice": true, "quote": true, "receipt": true}

// SetDocProject ordnet ein Dokument einem Projekt zu (projectID 0 = Zuordnung entfernen). Reine Auswertung:
// geht auch bei festgeschriebenen Rechnungen und ausgestellten Angeboten.
func (s *Store) SetDocProject(kind string, docID, projectID int64) error {
	if !projectDocKinds[kind] {
		return invalidf("unbekannte Dokumentart")
	}
	return s.withTx(func(tx *sql.Tx) error { return setDocProject(tx, kind, docID, projectID) })
}

func setDocProject(tx *sql.Tx, kind string, docID, projectID int64) error {
	table := map[string]string{"invoice": "invoices", "quote": "quotes", "receipt": "receipts"}[kind]
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE id = ?", docID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if projectID == 0 {
		_, err := tx.Exec("DELETE FROM project_docs WHERE kind = ? AND doc_id = ?", kind, docID)
		return err
	}
	if err := tx.QueryRow("SELECT COUNT(*) FROM projects WHERE id = ?", projectID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return invalidf("Projekt nicht gefunden.")
	}
	_, err := tx.Exec(`INSERT INTO project_docs(kind, doc_id, project_id) VALUES(?,?,?)
		ON CONFLICT(kind, doc_id) DO UPDATE SET project_id = excluded.project_id`, kind, docID, projectID)
	return err
}

// DocProject liefert das Projekt eines Dokuments (0 = keins).
func (s *Store) DocProject(kind string, docID int64) int64 {
	var id int64
	s.db.QueryRow("SELECT project_id FROM project_docs WHERE kind = ? AND doc_id = ?", kind, docID).Scan(&id)
	return id
}

// ProjectFinance ist die Finanzübersicht eines Projekts. Beträge in Cent.
type ProjectFinance struct {
	RevenueCents    int64 // netto aus festgeschriebenen Rechnungen und Stornos (Rechnungsdatum)
	PaidCents       int64 // darauf eingegangene Zahlungen (brutto, Erstattungen negativ)
	OpenCents       int64 // noch offen (brutto)
	CostCents       int64 // Ausgabenbelege: netto, bei Kleinunternehmern brutto (keine Vorsteuer)
	QuotesCents     int64 // offene und angenommene, noch nicht berechnete Angebote (netto)
	UnbilledMinutes int64 // abrechenbare, noch nicht abgerechnete Minuten nach Takt
	UnbilledCents   int64 // ihr Wert zum Stundensatz (Schätzung, netto)
	ResultCents     int64 // Umsatz − Kosten
	BudgetUsedCents int64 // Umsatz + nicht abgerechnete Zeiten
	BudgetPercent   int64 // vom Budget in € (0 ohne Budget)
	HoursPercent    int64 // erfasste Zeit vom Stundenbudget (0 ohne Budget)
}

// ProjectFinance rechnet die Übersicht eines Projekts.
func (s *Store) ProjectFinance(id int64) (*ProjectFinance, error) {
	p, err := s.Project(id)
	if err != nil {
		return nil, err
	}
	f := &ProjectFinance{}
	invs, err := s.Invoices(InvoiceFilter{ProjectID: id, Limit: -1})
	if err != nil {
		return nil, err
	}
	for _, inv := range invs {
		if inv.IsDraft() {
			continue
		}
		f.RevenueCents += inv.NetCents
		f.PaidCents += inv.PaidCents
		f.OpenCents += inv.OpenCents()
	}
	// Kosten netto, als Kleinunternehmer brutto (kein Vorsteuerabzug) – je Beleg nach dem Status an seinem Datum
	tl, err := loadTimeline(s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT r.receipt_date, r.net_cents, r.gross_cents FROM receipts r WHERE r.kind = 'expense'
		AND r.id IN (SELECT doc_id FROM project_docs WHERE kind = 'receipt' AND project_id = ?)`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d string
		var net, gross int64
		if err := rows.Scan(&d, &net, &gross); err != nil {
			rows.Close()
			return nil, err
		}
		if tl.At(d) {
			f.CostCents += gross
		} else {
			f.CostCents += net
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(q.net_cents), 0) FROM quotes q WHERE q.status IN ('open','accepted')
		AND q.id IN (SELECT doc_id FROM project_docs WHERE kind = 'quote' AND project_id = ?)`, id).Scan(&f.QuotesCents); err != nil {
		return nil, err
	}
	entries, err := s.TimeEntries(TimeFilter{ProjectID: id, Unbilled: true})
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Billable {
			f.UnbilledMinutes += RoundUpMinutes(e.Minutes, p.IncrementMinutes)
		}
	}
	f.UnbilledCents = MinutesValue(f.UnbilledMinutes, p.HourlyRateCents)
	f.ResultCents = f.RevenueCents - f.CostCents
	f.BudgetUsedCents = f.RevenueCents + f.UnbilledCents
	if p.BudgetCents > 0 {
		f.BudgetPercent = f.BudgetUsedCents * 100 / p.BudgetCents
	}
	if p.BudgetMinutes > 0 {
		f.HoursPercent = p.Minutes * 100 / p.BudgetMinutes
	}
	return f, nil
}

// RoundUpMinutes rundet eine Dauer auf den Abrechnungstakt auf (inc ≤ 1 = unverändert).
func RoundUpMinutes(m int64, inc int) int64 {
	if inc <= 1 || m <= 0 {
		return m
	}
	i := int64(inc)
	return (m + i - 1) / i * i
}

// HoursMilli rechnet Minuten in Stunden mit drei Nachkommastellen (Tausendstel, kaufmännisch gerundet):
// 90 min = 1,500 h; 50 min = 0,833 h; 20 min = 0,333 h.
func HoursMilli(minutes int64) int64 {
	if minutes < 0 {
		return -((-minutes*1000 + 30) / 60)
	}
	return (minutes*1000 + 30) / 60
}

// MinutesValue ist der Wert einer Dauer zum Stundensatz (kaufmännisch auf Cent gerundet).
func MinutesValue(minutes, rateCents int64) int64 {
	if minutes <= 0 || rateCents <= 0 {
		return 0
	}
	return (minutes*rateCents + 30) / 60
}

// ---------- Aufgaben ----------

type Task struct {
	ID        int64
	ProjectID int64
	Title     string
	DoneAt    string
	Position  int
	CreatedAt string
	Minutes   int64 // erfasste Zeit
}

func (t *Task) Done() bool { return t.DoneAt != "" }

// Tasks liefert die Aufgaben eines Projekts: offene zuerst, dann nach Reihenfolge.
func (s *Store) Tasks(projectID int64) ([]Task, error) {
	rows, err := s.db.Query(`SELECT t.id, t.project_id, t.title, t.done_at, t.position, t.created_at,
		COALESCE((SELECT SUM(e.minutes) FROM time_entries e WHERE e.task_id = t.id AND e.started_at IS NULL), 0)
		FROM project_tasks t WHERE t.project_id = ? ORDER BY t.done_at <> '', t.position, t.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.ProjectID, &t.Title, &t.DoneAt, &t.Position, &t.CreatedAt, &t.Minutes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) Task(id int64) (*Task, error) {
	t := &Task{}
	err := s.db.QueryRow("SELECT id, project_id, title, done_at, position, created_at FROM project_tasks WHERE id = ?", id).
		Scan(&t.ID, &t.ProjectID, &t.Title, &t.DoneAt, &t.Position, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

// AddTask legt eine Aufgabe am Ende der Liste an.
func (s *Store) AddTask(projectID int64, title string) (*Task, error) {
	title = strings.TrimSpace(title)
	switch {
	case title == "":
		return nil, invalidf("Bitte einen Titel für die Aufgabe angeben.")
	case utf8.RuneCountInString(title) > 200:
		return nil, invalidf("Der Titel ist zu lang (höchstens 200 Zeichen).")
	}
	if _, err := s.Project(projectID); err != nil {
		return nil, err
	}
	t := &Task{ProjectID: projectID, Title: title, CreatedAt: nowTS()}
	err := s.withTx(func(tx *sql.Tx) error {
		if err := tx.QueryRow("SELECT COALESCE(MAX(position), 0) + 1 FROM project_tasks WHERE project_id = ?", projectID).Scan(&t.Position); err != nil {
			return err
		}
		res, err := tx.Exec("INSERT INTO project_tasks(project_id, title, position, created_at) VALUES(?,?,?,?)", projectID, title, t.Position, t.CreatedAt)
		if err != nil {
			return err
		}
		t.ID, err = res.LastInsertId()
		return err
	})
	return t, err
}

// SetTaskDone hakt eine Aufgabe ab bzw. öffnet sie wieder.
func (s *Store) SetTaskDone(id int64, done bool) error {
	v := ""
	if done {
		v = nowTS()
	}
	res, err := s.db.Exec("UPDATE project_tasks SET done_at = ? WHERE id = ?", v, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RenameTask ändert den Titel einer Aufgabe.
func (s *Store) RenameTask(id int64, title string) error {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > 200 {
		return invalidf("Titel: 1 bis 200 Zeichen.")
	}
	res, err := s.db.Exec("UPDATE project_tasks SET title = ? WHERE id = ?", title, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTask löscht eine Aufgabe ohne Zeiteinträge.
func (s *Store) DeleteTask(id int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM time_entries WHERE task_id = ?", id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return invalidf("Zur Aufgabe gibt es %d Zeiteintrag/-einträge – bitte abhaken statt löschen.", n)
		}
		res, err := tx.Exec("DELETE FROM project_tasks WHERE id = ?", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}
