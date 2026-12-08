package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"billbird/internal/money"
	"billbird/internal/store"
)

// Projekte (Übersicht, Aufgaben, Dokumente, Finanzen) und Zeiterfassung (Stoppuhr, Nachtragen, Wochenbericht,
// Abrechnen als Rechnungsentwurf).

func (s *Server) projectList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := r.URL.Query()
	f := store.ProjectFilter{Status: q.Get("status"), Q: q.Get("q")}
	if f.Status != "" && f.Status != "all" && store.ProjectStatuses[f.Status] == "" {
		f.Status = ""
	}
	list, err := s.st.Projects(f)
	if err != nil {
		return err
	}
	return s.render(w, rs, "projects", Page{Title: "Projekte", Nav: "projects", Data: map[string]any{
		"List": list, "Filter": f, "Statuses": store.ProjectStatuses,
	}})
}

func (s *Server) renderProjectForm(w http.ResponseWriter, rs *reqState, p *store.Project, errMsg string) error {
	custs, err := s.st.Customers(false, "")
	if err != nil {
		return err
	}
	title := "Neues Projekt"
	if p.ID > 0 {
		title = "Projekt bearbeiten"
	}
	return s.render(w, rs, "project_edit", Page{Title: title, Nav: "projects", Error: errMsg, Data: map[string]any{
		"P": p, "Customers": custs, "Statuses": store.ProjectStatuses, "Increments": store.Increments,
	}})
}

func (s *Server) projectNew(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	p := &store.Project{Status: "active", IncrementMinutes: 1, CustomerID: formInt(r, "customer")}
	return s.renderProjectForm(w, rs, p, "")
}

func (s *Server) projectEdit(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.st.Project(id)
	if err != nil {
		return err
	}
	return s.renderProjectForm(w, rs, p, "")
}

func (s *Server) projectSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	p := &store.Project{}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if p, err = s.st.Project(id); err != nil {
			return err
		}
	}
	p.Name = r.FormValue("name")
	p.CustomerID = formInt(r, "customer_id")
	p.Status = r.FormValue("status")
	p.Description = strings.TrimSpace(r.FormValue("description"))
	p.IncrementMinutes = int(formInt(r, "increment"))
	var errs []string
	var err error
	if p.HourlyRateCents, err = formMoney(r, "rate"); err != nil {
		errs = append(errs, "Stundensatz: "+err.Error())
	}
	if p.BudgetCents, err = formMoney(r, "budget"); err != nil {
		errs = append(errs, "Budget: "+err.Error())
	}
	p.BudgetMinutes = 0
	if v := strings.TrimSpace(r.FormValue("budget_hours")); v != "" {
		// Stunden mit bis zu zwei Nachkommastellen, die volle Minuten ergeben (12,5 = 750 min; 0,33 geht nicht)
		h, err := money.Parse(v, 2)
		if err != nil || h < 0 || h*60%100 != 0 {
			errs = append(errs, "Stundenbudget: bitte in Stunden angeben, z. B. 40 oder 12,5.")
		} else {
			p.BudgetMinutes = h * 60 / 100
		}
	}
	if len(errs) > 0 {
		return s.renderProjectForm(w, rs, p, strings.Join(errs, " "))
	}
	isNew := p.ID == 0
	if err := s.st.SaveProject(p); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.renderProjectForm(w, rs, p, ve.Msg)
		}
		return err
	}
	action := "projekt geändert"
	if isNew {
		action = "projekt angelegt"
	}
	s.st.Audit(rs.user.Username, action, "project", p.ID, p.Name)
	return s.redirect(w, r, rs, fmt.Sprintf("/projects/%d", p.ID), "Projekt gespeichert.")
}

func (s *Server) projectShow(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.st.Project(id)
	if err != nil {
		return err
	}
	fin, err := s.st.ProjectFinance(id)
	if err != nil {
		return err
	}
	tasks, err := s.st.Tasks(id)
	if err != nil {
		return err
	}
	entries, err := s.st.TimeEntries(store.TimeFilter{ProjectID: id, Limit: 50})
	if err != nil {
		return err
	}
	invs, err := s.st.Invoices(store.InvoiceFilter{ProjectID: id, Limit: -1})
	if err != nil {
		return err
	}
	quotes, err := s.st.Quotes(store.QuoteFilter{ProjectID: id, Limit: -1})
	if err != nil {
		return err
	}
	receipts, err := s.st.Receipts(store.ReceiptFilter{ProjectID: id, Limit: -1})
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	return s.render(w, rs, "project", Page{Title: p.Name, Nav: "projects", Data: map[string]any{
		"P": p, "F": fin, "Tasks": tasks, "Entries": entries, "Invoices": invs, "Quotes": quotes, "Receipts": receipts,
		"Today": store.Today(), "SmallBusiness": settings.SmallBusiness,
	}})
}

func (s *Server) projectDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.st.Project(id)
	if err != nil {
		return err
	}
	if err := s.st.DeleteProject(id); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.redirect(w, r, rs, fmt.Sprintf("/projects/%d", id), ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "projekt gelöscht", "project", id, p.Name)
	return s.redirect(w, r, rs, "/projects", fmt.Sprintf("Projekt „%s“ gelöscht.", p.Name))
}

// ---------- Aufgaben ----------

func (s *Server) taskAdd(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/projects/%d#aufgaben", id)
	if _, err := s.st.AddTask(id, r.FormValue("title")); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, ve.Msg)
		}
		return err
	}
	return s.redirect(w, r, rs, back, "")
}

func (s *Server) taskUpdate(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := s.st.Task(id)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/projects/%d#aufgaben", t.ProjectID)
	switch r.FormValue("action") {
	case "done":
		err = s.st.SetTaskDone(id, true)
	case "open":
		err = s.st.SetTaskDone(id, false)
	case "rename":
		err = s.st.RenameTask(id, r.FormValue("title"))
	case "delete":
		err = s.st.DeleteTask(id)
	default:
		return badRequest("unbekannte Aktion")
	}
	if ve := (store.ValidationError{}); errors.As(err, &ve) {
		return s.redirect(w, r, rs, back, ve.Msg)
	}
	if err != nil {
		return err
	}
	return s.redirect(w, r, rs, back, "")
}

// ---------- Dokumente zuordnen ----------

var docPaths = map[string]string{"invoice": "/invoices/%d", "quote": "/quotes/%d", "receipt": "/receipts/%d"}

// projectLink ordnet eine Rechnung, ein Angebot oder einen Beleg einem Projekt zu (auch festgeschriebene:
// die Zuordnung steht nicht auf dem Dokument).
func (s *Server) projectLink(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	kind := r.FormValue("kind")
	path, ok := docPaths[kind]
	if !ok {
		return badRequest("unbekannte Dokumentart")
	}
	docID, pid := formInt(r, "doc"), formInt(r, "project")
	if docID <= 0 {
		return notFound()
	}
	back := fmt.Sprintf(path, docID)
	if err := s.st.SetDocProject(kind, docID, pid); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "projekt zugeordnet", kind, docID, strconv.FormatInt(pid, 10))
	if pid == 0 {
		return s.redirect(w, r, rs, back, "Projektzuordnung entfernt.")
	}
	return s.redirect(w, r, rs, back, "Projekt zugeordnet.")
}

// takeProject merkt sich die Projektauswahl einer Anfrage (für Formulare, auch nach Eingabefehlern).
func takeProject(r *http.Request, rs *reqState, key string) {
	_ = r.FormValue(key) // liest das Formular (auch multipart) ein
	if r.Form.Has(key) {
		rs.project, rs.projectSet = formInt(r, key), true
	}
}

// formProject ist das im Formular vorausgewählte Projekt eines Dokuments.
func (s *Server) formProject(rs *reqState, kind string, docID int64) int64 {
	if rs != nil && rs.projectSet {
		return rs.project
	}
	if docID == 0 {
		return 0
	}
	return s.st.DocProject(kind, docID)
}

// saveDocProject übernimmt die Projektauswahl eines Entwurfsformulars (nur wenn das Feld im Formular ist).
func (s *Server) saveDocProject(r *http.Request, kind string, docID int64) error {
	if !r.Form.Has("project") {
		return nil
	}
	pid := formInt(r, "project")
	if pid == s.st.DocProject(kind, docID) {
		return nil
	}
	err := s.st.SetDocProject(kind, docID, pid)
	if ve := (store.ValidationError{}); errors.As(err, &ve) {
		return nil // Projekt inzwischen gelöscht: Zuordnung bleibt, wie sie war
	}
	return err
}

// ---------- Zeiterfassung ----------

// weekParam liest ?jahr=&kw= (Standard: aktuelle Woche).
func weekParam(r *http.Request) (int, int) {
	y, w := time.Now().In(store.Loc).ISOWeek()
	if v, err := strconv.Atoi(r.URL.Query().Get("jahr")); err == nil && v >= 2000 && v <= 2100 {
		y = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("kw")); err == nil {
		w = v
	}
	return y, w
}

func (s *Server) timesPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	e := &store.TimeEntry{Date: store.Today(), Billable: true, ProjectID: formInt(r, "projekt")}
	return s.renderTimes(w, r, rs, e, "")
}

func (s *Server) renderTimes(w http.ResponseWriter, r *http.Request, rs *reqState, form *store.TimeEntry, errMsg string) error {
	y, wk := weekParam(r)
	if wk < 1 || wk > store.WeeksInYear(y) {
		y, wk = time.Now().In(store.Loc).ISOWeek()
	}
	rep, err := s.st.Week(y, wk)
	if err != nil {
		return err
	}
	projects, err := s.st.Projects(store.ProjectFilter{Status: "active"})
	if err != nil {
		return err
	}
	running, err := s.st.RunningTimer()
	if err != nil {
		return err
	}
	tasks := map[int64][]store.Task{}
	for _, p := range projects {
		ts, err := s.st.Tasks(p.ID)
		if err != nil {
			return err
		}
		for _, t := range ts {
			if !t.Done() {
				tasks[p.ID] = append(tasks[p.ID], t)
			}
		}
	}
	mon := store.ISOWeekStart(y, wk)
	py, pw := mon.AddDate(0, 0, -7).ISOWeek()
	ny, nw := mon.AddDate(0, 0, 7).ISOWeek()
	cy, cw := time.Now().In(store.Loc).ISOWeek()
	duration := ""
	if form.Minutes > 0 {
		duration = store.FormatMinutes(form.Minutes)
	}
	if v := r.FormValue("duration"); errMsg != "" && v != "" {
		duration = v
	}
	return s.render(w, rs, "times", Page{Title: "Zeiterfassung", Nav: "times", Error: errMsg, Data: map[string]any{
		"Week": rep, "Projects": projects, "Tasks": tasks, "Running": running, "Form": form, "Duration": duration,
		"Prev": fmt.Sprintf("?jahr=%d&kw=%d", py, pw), "Next": fmt.Sprintf("?jahr=%d&kw=%d", ny, nw),
		"IsCurrent": cy == y && cw == wk, "Current": fmt.Sprintf("?jahr=%d&kw=%d", cy, cw),
	}})
}

// entryFromForm liest einen Zeiteintrag (Projekt, Aufgabe, Datum, Dauer, Kommentar, abrechenbar).
func entryFromForm(r *http.Request, e *store.TimeEntry) error {
	e.ProjectID = formInt(r, "project_id")
	e.TaskID = formInt(r, "task_id")
	e.Date = strings.TrimSpace(r.FormValue("date"))
	e.Note = r.FormValue("note")
	e.Billable = r.FormValue("billable") == "1"
	m, err := store.ParseDuration(r.FormValue("duration"))
	if err != nil {
		return err
	}
	e.Minutes = m
	return nil
}

func (s *Server) timeSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	e := &store.TimeEntry{}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if e, err = s.st.TimeEntry(id); err != nil {
			return err
		}
	}
	err := entryFromForm(r, e)
	if err == nil {
		err = s.st.SaveTimeEntry(e)
	}
	var ve store.ValidationError
	if errors.As(err, &ve) {
		if e.ID > 0 {
			return s.renderTimeEdit(w, rs, e, r.FormValue("duration"), ve.Msg)
		}
		return s.renderTimes(w, r, rs, e, ve.Msg)
	}
	if err != nil {
		return err
	}
	return s.redirect(w, r, rs, backTo(r, "/times"), "Zeit gespeichert: "+store.FormatMinutes(e.Minutes)+" Std.")
}

// backTo liefert ein internes Rücksprungziel aus dem Formular (nur Pfade dieser Anwendung).
func backTo(r *http.Request, def string) string {
	b := r.FormValue("back")
	if strings.HasPrefix(b, "/") && !strings.HasPrefix(b, "//") && !strings.ContainsAny(b, "\\\r\n") {
		return b
	}
	return def
}

func (s *Server) renderTimeEdit(w http.ResponseWriter, rs *reqState, e *store.TimeEntry, duration, errMsg string) error {
	projects, err := s.st.Projects(store.ProjectFilter{Status: "all"})
	if err != nil {
		return err
	}
	tasks, err := s.st.Tasks(e.ProjectID)
	if err != nil {
		return err
	}
	if duration == "" && e.Minutes > 0 {
		duration = store.FormatMinutes(e.Minutes)
	}
	return s.render(w, rs, "time_edit", Page{Title: "Zeiteintrag", Nav: "times", Error: errMsg, Data: map[string]any{
		"E": e, "Projects": projects, "Tasks": tasks, "Duration": duration,
	}})
}

func (s *Server) timeEdit(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	e, err := s.st.TimeEntry(id)
	if err != nil {
		return err
	}
	return s.renderTimeEdit(w, rs, e, "", "")
}

func (s *Server) timeDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteTimeEntry(id); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.redirect(w, r, rs, backTo(r, "/times"), ve.Msg)
		}
		return err
	}
	return s.redirect(w, r, rs, backTo(r, "/times"), "Zeiteintrag gelöscht.")
}

func (s *Server) timerStart(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	_, stopped, err := s.st.StartTimer(formInt(r, "project_id"), formInt(r, "task_id"), r.FormValue("note"),
		r.FormValue("billable") == "1", time.Now())
	back := backTo(r, "/times")
	var ve store.ValidationError
	if errors.As(err, &ve) {
		return s.redirect(w, r, rs, back, ve.Msg)
	}
	if err != nil {
		return err
	}
	msg := "Stoppuhr läuft."
	if stopped != nil {
		msg = fmt.Sprintf("Vorherige Stoppuhr beendet (%s, %s Std.); neue Stoppuhr läuft.", stopped.ProjectName, store.FormatMinutes(stopped.Minutes))
	}
	return s.redirect(w, r, rs, back, msg)
}

func (s *Server) timerStop(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	e, err := s.st.StopTimer(time.Now())
	back := backTo(r, "/times")
	var ve store.ValidationError
	if errors.As(err, &ve) {
		if run, _ := s.st.RunningTimer(); run != nil {
			return s.redirect(w, r, rs, fmt.Sprintf("/times/%d", run.ID), ve.Msg)
		}
		return s.redirect(w, r, rs, back, ve.Msg)
	}
	if err != nil {
		return err
	}
	if e == nil {
		return s.redirect(w, r, rs, back, "Es läuft keine Stoppuhr.")
	}
	return s.redirect(w, r, rs, back, fmt.Sprintf("Stoppuhr beendet: %s Std. für %s.", store.FormatMinutes(e.Minutes), e.ProjectName))
}

// ---------- Abrechnen ----------

func (s *Server) projectBillForm(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.renderBill(w, rs, id, nil, "", "")
}

func (s *Server) renderBill(w http.ResponseWriter, rs *reqState, id int64, selected map[int64]bool, group, errMsg string) error {
	p, err := s.st.Project(id)
	if err != nil {
		return err
	}
	all, err := s.st.TimeEntries(store.TimeFilter{ProjectID: id, Unbilled: true})
	if err != nil {
		return err
	}
	var entries []store.TimeEntry
	for _, e := range all {
		if e.Billable {
			entries = append(entries, e)
		}
	}
	// älteste zuerst, wie auf der Rechnung
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	if selected == nil {
		selected = map[int64]bool{}
		for _, e := range entries {
			selected[e.ID] = true
		}
	}
	if group == "" {
		group = store.BillPerEntry
	}
	rounded := map[int64]int64{}
	for _, e := range entries {
		rounded[e.ID] = store.RoundUpMinutes(e.Minutes, p.IncrementMinutes)
	}
	return s.render(w, rs, "project_bill", Page{Title: "Zeiten abrechnen", Nav: "projects", Error: errMsg, Data: map[string]any{
		"P": p, "Entries": entries, "Selected": selected, "Group": group, "Rounded": rounded,
	}})
}

func (s *Server) projectBill(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.st.Project(id)
	if err != nil {
		return err
	}
	var ids []int64
	selected := map[int64]bool{}
	for _, v := range r.Form["entry"] {
		if eid, err := strconv.ParseInt(v, 10, 64); err == nil && eid > 0 {
			ids = append(ids, eid)
			selected[eid] = true
		}
	}
	group := r.FormValue("group")
	if p.CustomerID == 0 {
		return s.renderBill(w, rs, id, selected, group, "Dem Projekt ist kein Kunde zugeordnet – bitte erst im Projekt einen Kunden wählen.")
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	c, err := s.st.Customer(p.CustomerID)
	if err != nil {
		return err
	}
	inv := s.newDraft(settings)
	inv.ApplyCustomer(c)
	inv.ApplyTerms(store.TermsFor(c, settings))
	inv.Category = s.st.CustomerCategory(c.ID)
	inv, err = s.st.BillTimes(id, ids, group, p.HourlyRateCents, settings.DefaultTaxRateBP, inv)
	var ve store.ValidationError
	if errors.As(err, &ve) {
		return s.renderBill(w, rs, id, selected, group, ve.Msg)
	}
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "zeiten abgerechnet", "invoice", inv.ID, fmt.Sprintf("%s: %d Einträge, %s", p.Name, len(ids), money.EUR(inv.NetCents)))
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", inv.ID),
		fmt.Sprintf("Rechnungsentwurf mit %d Zeiteintrag/-einträgen erstellt – bitte prüfen und festschreiben.", len(ids)))
}
