package web

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"billbird/internal/invoice"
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
	rebill, err := s.st.RebillableReceipts(id)
	if err != nil {
		return err
	}
	return s.render(w, rs, "project", Page{Title: p.Name, Nav: "projects", Data: map[string]any{
		"P": p, "F": fin, "Tasks": tasks, "Entries": entries, "Invoices": invs, "Quotes": quotes, "Receipts": receipts,
		"Today": store.Today(), "SmallBusiness": settings.SmallBusiness, "Rebillable": len(rebill) > 0,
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
	return s.renderBill(w, rs, id, billState{}, "")
}

// billState ist die Auswahl im Formular „Abrechnen“ (nil-Maps = alles ausgewählt).
type billState struct {
	times, receipts map[int64]bool
	group, markup   string
}

func (s *Server) renderBill(w http.ResponseWriter, rs *reqState, id int64, st billState, errMsg string) error {
	p, err := s.st.Project(id)
	if err != nil {
		return err
	}
	all, err := s.st.TimeEntries(store.TimeFilter{ProjectID: id, Unbilled: true})
	if err != nil {
		return err
	}
	var entries []store.TimeEntry
	for i := len(all) - 1; i >= 0; i-- { // älteste zuerst, wie auf der Rechnung
		if all[i].Billable {
			entries = append(entries, all[i])
		}
	}
	receipts, err := s.st.RebillableReceipts(id)
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	if st.times == nil {
		st.times = map[int64]bool{}
		for _, e := range entries {
			st.times[e.ID] = true
		}
	}
	if st.receipts == nil {
		st.receipts = map[int64]bool{}
	}
	if st.group == "" {
		st.group = store.BillPerEntry
	}
	rounded := map[int64]int64{}
	for _, e := range entries {
		rounded[e.ID] = store.RoundUpMinutes(e.Minutes, p.IncrementMinutes)
	}
	return s.render(w, rs, "project_bill", Page{Title: "Abrechnen", Nav: "projects", Error: errMsg, Data: map[string]any{
		"P": p, "Entries": entries, "Selected": st.times, "Group": st.group, "Rounded": rounded,
		"Receipts": receipts, "SelectedReceipts": st.receipts, "Markup": st.markup, "SmallBusiness": settings.SmallBusiness,
	}})
}

func formIDs(r *http.Request, key string) ([]int64, map[int64]bool) {
	var ids []int64
	sel := map[int64]bool{}
	for _, v := range r.Form[key] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 && !sel[id] {
			ids = append(ids, id)
			sel[id] = true
		}
	}
	return ids, sel
}

// formMarkup liest einen Aufschlag in Prozent (leer = 0) als Basispunkte.
func formMarkup(r *http.Request) (int64, error) {
	v := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r.FormValue("markup")), "%"))
	if v == "" {
		return 0, nil
	}
	bp, err := money.Parse(v, 2)
	if err != nil || bp < 0 || bp > store.MaxMarkupBP {
		return 0, store.ValidationError{Msg: "Aufschlag: 0 bis 100 %."}
	}
	return bp, nil
}

// billDraft legt den Kopf eines Rechnungsentwurfs an einen Kunden an (wie „Neue Rechnung“ für diesen Kunden).
func (s *Server) billDraft(customerID int64) (*store.Invoice, store.Settings, error) {
	settings, err := s.st.Settings()
	if err != nil {
		return nil, settings, err
	}
	c, err := s.st.Customer(customerID)
	if err != nil {
		return nil, settings, err
	}
	inv := s.newDraft(settings)
	inv.ApplyCustomer(c)
	inv.ApplyTerms(store.TermsFor(c, settings))
	inv.Category = s.st.CustomerCategory(c.ID)
	return inv, settings, nil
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
	timeIDs, selTimes := formIDs(r, "entry")
	receiptIDs, selReceipts := formIDs(r, "receipt")
	st := billState{times: selTimes, receipts: selReceipts, group: r.FormValue("group"), markup: r.FormValue("markup")}
	if p.CustomerID == 0 {
		return s.renderBill(w, rs, id, st, "Dem Projekt ist kein Kunde zugeordnet – bitte erst im Projekt einen Kunden wählen.")
	}
	markup, err := formMarkup(r)
	var ve store.ValidationError
	if errors.As(err, &ve) {
		return s.renderBill(w, rs, id, st, ve.Msg)
	}
	inv, settings, err := s.billDraft(p.CustomerID)
	if err != nil {
		return err
	}
	inv, err = s.st.Bill(store.BillRequest{ProjectID: id, TimeIDs: timeIDs, ReceiptIDs: receiptIDs, Group: st.group,
		RateCents: p.HourlyRateCents, RateBP: settings.DefaultTaxRateBP, MarkupBP: markup}, inv)
	if errors.As(err, &ve) {
		return s.renderBill(w, rs, id, st, ve.Msg)
	}
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "abgerechnet", "invoice", inv.ID,
		fmt.Sprintf("%s: %d Zeiteinträge, %d Belege, %s", p.Name, len(timeIDs), len(receiptIDs), money.EUR(inv.NetCents)))
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", inv.ID),
		fmt.Sprintf("Rechnungsentwurf mit %d Zeiteintrag/-einträgen und %d Beleg(en) erstellt – bitte prüfen und festschreiben.", len(timeIDs), len(receiptIDs)))
}

// receiptRebill berechnet einen Ausgabenbeleg einem Kunden weiter (neuer Rechnungsentwurf mit einer Position).
func (s *Server) receiptRebill(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	rc, err := s.st.Receipt(id)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/receipts/%d", id)
	cid := formInt(r, "customer_id")
	if cid <= 0 {
		return s.redirect(w, r, rs, back, "Bitte einen Kunden wählen.")
	}
	markup, err := formMarkup(r)
	var ve store.ValidationError
	if errors.As(err, &ve) {
		return s.redirect(w, r, rs, back, ve.Msg)
	}
	inv, settings, err := s.billDraft(cid)
	if errors.Is(err, store.ErrNotFound) {
		return s.redirect(w, r, rs, back, "Kunde nicht gefunden.")
	}
	if err != nil {
		return err
	}
	pid := s.st.DocProject("receipt", id)
	inv, err = s.st.Bill(store.BillRequest{ProjectID: pid, ReceiptIDs: []int64{id}, RateBP: settings.DefaultTaxRateBP, MarkupBP: markup}, inv)
	if errors.As(err, &ve) {
		return s.redirect(w, r, rs, back, ve.Msg)
	}
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "beleg weiterberechnet", "invoice", inv.ID, rc.Number+" "+money.EUR(inv.NetCents))
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", inv.ID), "Rechnungsentwurf mit Beleg "+rc.Number+" erstellt – bitte prüfen und festschreiben.")
}

// invoiceTimesheet liefert den Stundennachweis einer Rechnung: festgeschrieben den gespeicherten, beim Entwurf eine
// Vorschau mit Wasserzeichen.
func (s *Server) invoiceTimesheet(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	var pdf []byte
	name := fmt.Sprintf("Stundennachweis-Entwurf-%d.pdf", id)
	if inv.IsDraft() {
		ts, err := s.st.Timesheet(id)
		if err != nil {
			return err
		}
		if ts == nil {
			return notFound()
		}
		settings, err := s.st.DocumentSettings()
		if err != nil {
			return err
		}
		if pdf, err = invoice.RenderTimesheet(ts, settings, true); err != nil {
			return err
		}
	} else {
		if pdf, err = s.st.TimesheetPDF(id); err != nil {
			return err
		}
		name = "Stundennachweis-" + inv.Number + ".pdf"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, safeFilename(name)))
	_, err = w.Write(pdf)
	return err
}

// timesExport liefert Zeiteinträge als CSV (Semikolon, UTF-8 mit BOM): Zeitraum ?von=&bis=, optional ?projekt=.
// Ohne Zeitraum alle Einträge. Laufende Stoppuhren fehlen.
func (s *Server) timesExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := r.URL.Query()
	f := store.TimeFilter{ProjectID: formInt(r, "projekt")}
	for _, d := range []struct {
		key string
		dst *string
	}{{"von", &f.From}, {"bis", &f.To}} {
		if v := strings.TrimSpace(q.Get(d.key)); v != "" {
			if !validDate(v) {
				return badRequest("ungültiges Datum „" + v + "“")
			}
			*d.dst = v
		}
	}
	if f.From != "" && f.To != "" && f.From > f.To {
		return badRequest("„von“ liegt nach „bis“")
	}
	list, err := s.st.TimeEntries(f)
	if err != nil {
		return err
	}
	incr := map[int64]int{}
	name := "zeiten"
	if f.From != "" || f.To != "" {
		name += "-" + f.From + "-" + f.To
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, safeFilename(strings.TrimRight(name, "-"))))
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Datum", "Projekt", "Kunde", "Aufgabe", "Kommentar", "Dauer (h:mm)", "Minuten", "Stunden", "Abrechenbar",
		"Berechnet (Minuten, nach Takt)", "Rechnung"})
	for i := len(list) - 1; i >= 0; i-- { // älteste zuerst
		e := list[i]
		inc, ok := incr[e.ProjectID]
		if !ok {
			inc = 1
			if p, err := s.st.Project(e.ProjectID); err == nil {
				inc = p.IncrementMinutes
			}
			incr[e.ProjectID] = inc
		}
		billable, billed := "nein", ""
		if e.Billable {
			billable = "ja"
			billed = strconv.FormatInt(store.RoundUpMinutes(e.Minutes, inc), 10)
		}
		invoice := e.InvoiceNumber
		if e.Billed() && invoice == "" {
			invoice = "Entwurf"
		}
		cw.Write([]string{e.Date, csvSafe(e.ProjectName), csvSafe(e.CustName), csvSafe(e.TaskTitle), csvSafe(e.Note),
			store.FormatMinutes(e.Minutes), strconv.FormatInt(e.Minutes, 10), money.Format(store.HoursMilli(e.Minutes), 3),
			billable, billed, invoice})
	}
	cw.Flush()
	return cw.Error()
}

// timesReport zeigt den Jahres- (?jahr=) bzw. Monatsbericht (?jahr=&monat=) der Zeiten: Summen je Projekt.
func (s *Server) timesReport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	now := time.Now().In(store.Loc)
	year, month := now.Year(), 0
	q := r.URL.Query()
	if v := q.Get("jahr"); v != "" {
		y, err := strconv.Atoi(v)
		if err != nil || y < 2000 || y > 2100 {
			return badRequest("ungültiges Jahr")
		}
		year = y
	}
	if v := q.Get("monat"); v != "" {
		m, err := strconv.Atoi(v)
		if err != nil || m < 1 || m > 12 {
			return badRequest("ungültiger Monat")
		}
		month = m
	}
	rep, err := s.st.TimeReport(year, month)
	if err != nil {
		return err
	}
	title := fmt.Sprintf("Zeiten %d", year)
	prev, next := fmt.Sprintf("?jahr=%d", year-1), fmt.Sprintf("?jahr=%d", year+1)
	if month > 0 {
		title = fmt.Sprintf("Zeiten %s %d", monthNames[month-1], year)
		p := time.Date(year, time.Month(month), 1, 12, 0, 0, 0, store.Loc)
		pm, nm := p.AddDate(0, -1, 0), p.AddDate(0, 1, 0)
		prev = fmt.Sprintf("?jahr=%d&monat=%d", pm.Year(), int(pm.Month()))
		next = fmt.Sprintf("?jahr=%d&monat=%d", nm.Year(), int(nm.Month()))
	}
	return s.render(w, rs, "times_report", Page{Title: title, Nav: "times", Data: map[string]any{
		"R": rep, "Title": title, "Prev": prev, "Next": next, "Months": monthNames,
	}})
}
