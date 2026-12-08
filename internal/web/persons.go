package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/store"
)

// Weitere Ansprechpartner an Kunden und Lieferanten (Karte auf der Kontaktseite).

func personEntity(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, "/suppliers/") {
		return "supplier"
	}
	return "customer"
}

func (s *Server) personSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	entity := personEntity(r)
	back := fmt.Sprintf("/%ss/%d#ansprechpartner", entity, id)
	p := &store.Person{Entity: entity, EntityID: id, ID: formInt(r, "person_id"), Name: r.FormValue("name"), Role: r.FormValue("role"),
		Email: r.FormValue("email"), Phone: r.FormValue("phone"), Notes: r.FormValue("notes"), CopyDocs: r.FormValue("copy_docs") == "1"}
	if err := s.st.SavePerson(p); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, "Nicht gespeichert: "+ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "ansprechpartner gespeichert", entity, id, p.Name)
	return s.redirect(w, r, rs, back, "Ansprechpartner „"+p.Name+"“ gespeichert.")
}

func (s *Server) personDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.st.DeletePerson(id)
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "ansprechpartner gelöscht", p.Entity, p.EntityID, p.Name)
	return s.redirect(w, r, rs, fmt.Sprintf("/%ss/%d#ansprechpartner", p.Entity, p.EntityID), "Ansprechpartner „"+p.Name+"“ gelöscht.")
}
