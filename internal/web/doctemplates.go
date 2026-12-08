package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"billbird/internal/store"
)

// Textvorlagen für Rechnungen und Angebote verwalten (Einstellungen → Vorlagen).

func (s *Server) docTemplateList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	all, err := s.st.DocTemplates("")
	if err != nil {
		return err
	}
	form := &store.DocTemplate{Kind: "invoice"}
	if k := r.URL.Query().Get("art"); store.DocTemplateKinds[k] != "" {
		form.Kind = k
	}
	if id, _ := strconv.ParseInt(r.URL.Query().Get("edit"), 10, 64); id > 0 {
		if form, err = s.st.DocTemplate(id); err != nil {
			return err
		}
	}
	return s.renderDocTemplates(w, rs, all, form, "")
}

func (s *Server) renderDocTemplates(w http.ResponseWriter, rs *reqState, all []store.DocTemplate, form *store.DocTemplate, errMsg string) error {
	byKind := map[string][]store.DocTemplate{}
	for _, t := range all {
		byKind[t.Kind] = append(byKind[t.Kind], t)
	}
	return s.render(w, rs, "doc_templates", Page{Title: "Textvorlagen", Nav: "settings", Error: errMsg, Data: map[string]any{
		"Invoice": byKind["invoice"], "Quote": byKind["quote"], "Form": form, "Kinds": store.DocTemplateKinds,
	}})
}

func (s *Server) docTemplateSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	t := &store.DocTemplate{Kind: r.FormValue("kind"), Name: r.FormValue("name"), Subject: r.FormValue("subject"),
		Intro: r.FormValue("intro"), Closing: r.FormValue("closing")}
	t.ID, _ = strconv.ParseInt(r.FormValue("id"), 10, 64)
	isNew := t.ID == 0
	if !isNew { // die Dokumentart einer Vorlage bleibt, was sie war
		old, err := s.st.DocTemplate(t.ID)
		if err != nil {
			return err
		}
		t.Kind = old.Kind
	}
	if err := s.st.SaveDocTemplate(t); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			all, err := s.st.DocTemplates("")
			if err != nil {
				return err
			}
			return s.renderDocTemplates(w, rs, all, t, ve.Msg)
		}
		return err
	}
	action := "textvorlage geändert"
	if isNew {
		action = "textvorlage angelegt"
	}
	s.st.Audit(rs.user.Username, action, "doc_template", t.ID, t.Name)
	return s.redirect(w, r, rs, "/settings/vorlagen", fmt.Sprintf("Vorlage „%s“ gespeichert.", t.Name))
}

func (s *Server) docTemplateDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := s.st.DeleteDocTemplate(id)
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "textvorlage gelöscht", "doc_template", t.ID, t.Name)
	return s.redirect(w, r, rs, "/settings/vorlagen", fmt.Sprintf("Vorlage „%s“ gelöscht. Damit erstellte Dokumente behalten ihre Texte.", t.Name))
}

// applyDocTemplate übernimmt beim Anlegen (?vorlage=ID) die Texte einer Vorlage passender Art in den Entwurf.
func (s *Server) applyDocTemplate(r *http.Request, kind string, inv *store.Invoice) error {
	id := formInt(r, "vorlage")
	if id <= 0 {
		return nil
	}
	t, err := s.st.DocTemplate(id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && t.Kind != kind) {
		return nil // unbekannte oder fremde Vorlage: Standardtexte bleiben
	}
	if err != nil {
		return err
	}
	inv.Subject, inv.Intro, inv.Closing = t.Subject, t.Intro, t.Closing
	return nil
}
