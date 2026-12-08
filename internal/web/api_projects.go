package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"billbird/internal/store"
)

// API für Projekte und Zeiten: Projekte lesen und anlegen, Zeiten lesen und erfassen (z. B. aus einem anderen
// Zeiterfassungs- oder Ticketsystem). Abrechnen geht nur über die Oberfläche.

type apiProject struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	CustomerID       int64  `json:"customer_id"`
	Status           string `json:"status"`
	Description      string `json:"description"`
	HourlyRateCents  int64  `json:"hourly_rate_cents"`
	BudgetCents      int64  `json:"budget_cents"`
	BudgetMinutes    int64  `json:"budget_minutes"`
	IncrementMinutes int    `json:"increment_minutes"`
	Minutes          int64  `json:"minutes"`          // erfasst (ohne laufende Stoppuhr)
	UnbilledMinutes  int64  `json:"unbilled_minutes"` // abrechenbar, noch nicht abgerechnet (wie erfasst, ohne Takt)
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
	Finance          *struct {
		RevenueCents    int64 `json:"revenue_cents"`
		PaidCents       int64 `json:"paid_cents"`
		OpenCents       int64 `json:"open_cents"`
		CostCents       int64 `json:"cost_cents"`
		ResultCents     int64 `json:"result_cents"`
		UnbilledMinutes int64 `json:"unbilled_billed_minutes"` // nach Abrechnungstakt
		UnbilledCents   int64 `json:"unbilled_cents"`
	} `json:"finance,omitempty"`
}

func toAPIProject(p *store.Project) apiProject {
	return apiProject{ID: p.ID, Name: p.Name, CustomerID: p.CustomerID, Status: p.Status, Description: p.Description,
		HourlyRateCents: p.HourlyRateCents, BudgetCents: p.BudgetCents, BudgetMinutes: p.BudgetMinutes, IncrementMinutes: p.IncrementMinutes,
		Minutes: p.Minutes, UnbilledMinutes: p.UnbilledMinutes, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

type apiTime struct {
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	TaskID      int64  `json:"task_id"`
	Task        string `json:"task"`
	Date        string `json:"date"`
	Minutes     int64  `json:"minutes"`
	Note        string `json:"note"`
	Billable    bool   `json:"billable"`
	InvoiceID   int64  `json:"invoice_id"` // 0 = noch nicht abgerechnet
	ExternalRef string `json:"external_ref"`
	CreatedAt   string `json:"created_at"`
	Existing    bool   `json:"existing,omitempty"`
}

func toAPITime(e *store.TimeEntry) apiTime {
	return apiTime{ID: e.ID, ProjectID: e.ProjectID, TaskID: e.TaskID, Task: e.TaskTitle, Date: e.Date, Minutes: e.Minutes, Note: e.Note,
		Billable: e.Billable, InvoiceID: e.InvoiceID, ExternalRef: e.ExternalRef, CreatedAt: e.CreatedAt}
}

func decodeStrict(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest("JSON ungültig: " + err.Error())
	}
	return nil
}

func (s *Server) apiProjects(w http.ResponseWriter, r *http.Request, actor string) error {
	st := r.URL.Query().Get("status")
	if st != "" && st != "all" && store.ProjectStatuses[st] == "" {
		return badRequest("status: active, paused, done oder all")
	}
	list, err := s.st.Projects(store.ProjectFilter{Status: st, CustomerID: formInt(r, "customer_id")})
	if err != nil {
		return err
	}
	out := make([]apiProject, 0, len(list))
	for k := range list {
		out = append(out, toAPIProject(&list[k]))
	}
	return writeJSON(w, 200, map[string]any{"projects": out})
}

func (s *Server) apiGetProject(w http.ResponseWriter, r *http.Request, actor string) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.st.Project(id)
	if err != nil {
		return err
	}
	f, err := s.st.ProjectFinance(id)
	if err != nil {
		return err
	}
	out := toAPIProject(p)
	out.Finance = &struct {
		RevenueCents    int64 `json:"revenue_cents"`
		PaidCents       int64 `json:"paid_cents"`
		OpenCents       int64 `json:"open_cents"`
		CostCents       int64 `json:"cost_cents"`
		ResultCents     int64 `json:"result_cents"`
		UnbilledMinutes int64 `json:"unbilled_billed_minutes"`
		UnbilledCents   int64 `json:"unbilled_cents"`
	}{f.RevenueCents, f.PaidCents, f.OpenCents, f.CostCents, f.ResultCents, f.UnbilledMinutes, f.UnbilledCents}
	return writeJSON(w, 200, out)
}

func (s *Server) apiCreateProject(w http.ResponseWriter, r *http.Request, actor string) error {
	var req struct {
		Name             string `json:"name"`
		CustomerID       int64  `json:"customer_id"`
		Status           string `json:"status"`
		Description      string `json:"description"`
		HourlyRateCents  int64  `json:"hourly_rate_cents"`
		BudgetCents      int64  `json:"budget_cents"`
		BudgetMinutes    int64  `json:"budget_minutes"`
		IncrementMinutes int    `json:"increment_minutes"`
	}
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	if req.Status == "" {
		req.Status = "active"
	}
	if req.IncrementMinutes == 0 {
		req.IncrementMinutes = 1
	}
	p := &store.Project{Name: req.Name, CustomerID: req.CustomerID, Status: req.Status, Description: strings.TrimSpace(req.Description),
		HourlyRateCents: req.HourlyRateCents, BudgetCents: req.BudgetCents, BudgetMinutes: req.BudgetMinutes, IncrementMinutes: req.IncrementMinutes}
	if err := s.st.SaveProject(p); err != nil {
		return err
	}
	s.st.Audit(actor, "projekt angelegt", "project", p.ID, p.Name)
	if p, err := s.st.Project(p.ID); err == nil {
		return writeJSON(w, http.StatusCreated, toAPIProject(p))
	}
	return writeJSON(w, http.StatusCreated, toAPIProject(p))
}

func (s *Server) apiProjectTimes(w http.ResponseWriter, r *http.Request, actor string) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.st.Project(id); err != nil {
		return err
	}
	q := r.URL.Query()
	f := store.TimeFilter{ProjectID: id, From: q.Get("from"), To: q.Get("to"), Unbilled: q.Get("unbilled") == "true"}
	for _, d := range []string{f.From, f.To} {
		if d != "" && !validDate(d) {
			return badRequest("Datum muss YYYY-MM-DD sein: " + d)
		}
	}
	list, err := s.st.TimeEntries(f)
	if err != nil {
		return err
	}
	out := make([]apiTime, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- { // älteste zuerst
		out = append(out, toAPITime(&list[i]))
	}
	return writeJSON(w, 200, map[string]any{"times": out})
}

func (s *Server) apiCreateTime(w http.ResponseWriter, r *http.Request, actor string) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req struct {
		Date        string `json:"date"`
		Minutes     int64  `json:"minutes"`
		Note        string `json:"note"`
		Billable    *bool  `json:"billable"`
		TaskID      int64  `json:"task_id"`
		ExternalRef string `json:"external_ref"`
	}
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	if req.ExternalRef != "" {
		if e, err := s.st.TimeEntryByExternalRef(req.ExternalRef); err == nil {
			if e.ProjectID != id {
				return httpError{409, "external_ref gehört zu einem Zeiteintrag in einem anderen Projekt"}
			}
			resp := toAPITime(e)
			resp.Existing = true
			return writeJSON(w, http.StatusOK, resp)
		}
	}
	if _, err := s.st.Project(id); err != nil {
		return err
	}
	if req.Date == "" {
		req.Date = store.Today()
	}
	if !validDate(req.Date) {
		return badRequest("date muss YYYY-MM-DD sein")
	}
	e := &store.TimeEntry{ProjectID: id, TaskID: req.TaskID, Date: req.Date, Minutes: req.Minutes, Note: req.Note,
		Billable: req.Billable == nil || *req.Billable, ExternalRef: req.ExternalRef}
	err = s.st.SaveTimeEntry(e)
	if errors.Is(err, store.ErrDuplicateRef) {
		return httpError{409, "external_ref gleichzeitig doppelt angelegt – Aufruf wiederholen"}
	}
	if err != nil {
		return err
	}
	s.st.Audit(actor, "zeit erfasst", "project", id, store.FormatMinutes(e.Minutes))
	saved, err := s.st.TimeEntry(e.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, toAPITime(saved))
}
