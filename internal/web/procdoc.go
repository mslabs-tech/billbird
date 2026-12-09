package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/buildinfo"
	"billbird/internal/procdoc"
	"billbird/internal/store"
)

// Verfahrensdokumentation (GoBD): betriebsindividuelle Angaben liegen nur in der
// Datenbank; jede Fassung wird als unveränderliche Version gespeichert.

func (s *Server) procdocEnv() procdoc.Env {
	return procdoc.Env{
		MailEnabled: s.cfg.Mail.Enabled(),
		BankAPI:     s.cfg.Bank != nil,
		BankSyncH:   int(s.cfg.BankSyncEvery.Hours()),
		Version:     buildinfo.String(),
		Released:    buildinfo.Released(),
	}
}

func (s *Server) procdocBuild(a procdoc.Answers) (string, error) {
	settings, err := s.st.Settings()
	if err != nil {
		return "", err
	}
	facts, err := s.st.ProcDocFacts()
	if err != nil {
		return "", err
	}
	env := s.procdocEnv()
	if env.Versions, err = s.st.Versions(); err != nil {
		return "", err
	}
	return procdoc.Build(a, settings, facts, env), nil
}

func (s *Server) procdocPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	a := procdoc.Defaults()
	var current *store.ProcDocVersion
	if v, err := s.st.LatestProcDoc(); err == nil {
		current = v
		if err := json.Unmarshal([]byte(v.Answers), &a); err != nil {
			return err
		}
		a.ValidFrom = store.Today() // neue Fassung gilt ab heute, sofern nicht geändert
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return s.renderProcdoc(w, rs, a, current, "", "")
}

func (s *Server) renderProcdoc(w http.ResponseWriter, rs *reqState, a procdoc.Answers, current *store.ProcDocVersion, preview, errMsg string) error {
	versions, err := s.st.ProcDocVersions()
	if err != nil {
		return err
	}
	data := map[string]any{"A": a, "Versions": versions, "Missing": a.Missing()}
	if current != nil {
		data["Current"], data["CurrentBlocks"] = current, procdoc.Blocks(current.Document)
	}
	if preview != "" {
		data["Preview"] = procdoc.Blocks(preview)
	}
	return s.render(w, rs, "procdoc", Page{Title: "Verfahrensdokumentation", Nav: "settings", Error: errMsg, Data: data})
}

func (s *Server) procdocSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	a := procdoc.Answers{
		ValidFrom: formDate(r, "valid_from"), LegalForm: f("legal_form"), Activity: f("activity"),
		Responsible: f("responsible"), TaxAdvisor: f("tax_advisor"), Hosting: f("hosting"), Backup: f("backup"),
		OtherSystems: f("other_systems"), PaperReceipts: f("paper_receipts"), ScanProcess: f("scan_process"),
		Cash: f("cash"), Notes: f("notes"),
	}
	switch a.PaperReceipts {
	case "keep", "scan", "none":
	default:
		a.PaperReceipts = "keep"
	}
	for _, v := range []string{a.Activity, a.Responsible, a.TaxAdvisor, a.Hosting, a.Backup, a.OtherSystems, a.ScanProcess, a.Cash, a.Notes} {
		if len(v) > 20000 {
			return badRequest("Text zu lang")
		}
	}
	doc, err := s.procdocBuild(a)
	if err != nil {
		return err
	}
	current, _ := s.st.LatestProcDoc()
	if r.FormValue("action") == "preview" {
		return s.renderProcdoc(w, rs, a, current, doc, "")
	}
	if m := a.Missing(); len(m) > 0 {
		return s.renderProcdoc(w, rs, a, current, doc, "Bitte noch ausfüllen: "+strings.Join(m, ", "))
	}
	answers, _ := json.Marshal(a)
	v, created, err := s.st.SaveProcDoc(rs.user.Username, a.ValidFrom, string(answers), doc)
	if ve := (store.ValidationError{}); errors.As(err, &ve) {
		return s.renderProcdoc(w, rs, a, current, doc, ve.Msg)
	}
	if err != nil {
		return err
	}
	if !created {
		return s.redirect(w, r, rs, "/settings/verfahrensdoku", "Keine Änderung – es wurde keine neue Version angelegt.")
	}
	s.st.Audit(rs.user.Username, "verfahrensdokumentation gespeichert", "procdoc", v.ID, "gültig ab "+a.ValidFrom)
	return s.redirect(w, r, rs, "/settings/verfahrensdoku", fmt.Sprintf("Version %d gespeichert.", v.ID))
}

func (s *Server) procdocPDF(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	v, err := s.st.ProcDoc(id)
	if err != nil {
		return err
	}
	pdf, err := procdoc.PDF(v.Document, fmt.Sprintf("Verfahrensdokumentation · Version %d · gültig ab %s · gespeichert %s von %s",
		v.ID, germanDay(v.ValidFrom), germanDay(v.CreatedAt[:10]), v.Actor))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="verfahrensdokumentation-v%d.pdf"`, v.ID))
	_, err = w.Write(pdf)
	return err
}

func germanDay(d string) string {
	if len(d) == 10 {
		return d[8:10] + "." + d[5:7] + "." + d[0:4]
	}
	return d
}
