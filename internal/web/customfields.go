package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"billbird/internal/store"
)

// Eigene Datenfelder an Kunden und Lieferanten: Verwaltung unter Einstellungen → Eigene Felder, Eingabe im
// Formular des Kontakts (Felder cf_<id>, nur ausgewertet mit dem Marker cf_form).

func (s *Server) customFieldList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	form := &store.CustomField{Entity: "customer"}
	if e := r.URL.Query().Get("art"); e == "supplier" {
		form.Entity = e
	}
	if id, _ := strconv.ParseInt(r.URL.Query().Get("edit"), 10, 64); id > 0 {
		var err error
		if form, err = s.st.CustomField(id); err != nil {
			return err
		}
	}
	return s.renderCustomFields(w, rs, form, "")
}

func (s *Server) renderCustomFields(w http.ResponseWriter, rs *reqState, form *store.CustomField, errMsg string) error {
	cust, err := s.st.CustomFields("customer")
	if err != nil {
		return err
	}
	supp, err := s.st.CustomFields("supplier")
	if err != nil {
		return err
	}
	return s.render(w, rs, "custom_fields", Page{Title: "Eigene Felder", Nav: "settings", Error: errMsg, Data: map[string]any{
		"Customer": cust, "Supplier": supp, "Form": form, "MaxLabel": store.MaxFieldLabel, "MaxDoc": store.MaxDocFields,
		"MaxDocValue": store.MaxDocFieldValue,
	}})
}

func (s *Server) customFieldSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	f := &store.CustomField{Entity: r.FormValue("entity"), Label: r.FormValue("label"), OnDocuments: r.FormValue("on_documents") == "1"}
	f.ID, _ = strconv.ParseInt(r.FormValue("id"), 10, 64)
	f.Position = int(formInt(r, "position"))
	isNew := f.ID == 0
	if err := s.st.SaveCustomField(f); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.renderCustomFields(w, rs, f, ve.Msg)
		}
		return err
	}
	action := "eigenes feld geändert"
	if isNew {
		action = "eigenes feld angelegt"
	}
	s.st.Audit(rs.user.Username, action, "custom_field", f.ID, f.Label)
	return s.redirect(w, r, rs, "/settings/felder", fmt.Sprintf("Feld „%s“ gespeichert.", f.Label))
}

func (s *Server) customFieldDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	f, err := s.st.DeleteCustomField(id)
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "eigenes feld gelöscht", "custom_field", f.ID, fmt.Sprintf("%s (%d Werte)", f.Label, f.Uses))
	return s.redirect(w, r, rs, "/settings/felder", fmt.Sprintf("Feld „%s“ mit allen Werten gelöscht. Rechnungen und Angebote behalten die übernommenen Angaben.", f.Label))
}

// fieldValuesFromForm liest die eigenen Felder aus dem Formular eines Kontakts (nil ohne Marker cf_form).
func fieldValuesFromForm(r *http.Request) map[int64]string {
	if r.FormValue("cf_form") != "1" {
		return nil
	}
	out := map[int64]string{}
	for k := range r.Form {
		if id, err := strconv.ParseInt(strings.TrimPrefix(k, "cf_"), 10, 64); err == nil && strings.HasPrefix(k, "cf_") && id > 0 {
			out[id] = strings.TrimSpace(r.FormValue(k))
		}
	}
	return out
}

// contactFields liefert die Felder eines Kontakts; posted überschreibt die gespeicherten Werte (Formular mit Fehler).
func (s *Server) contactFields(entity string, id int64, posted map[int64]string) ([]store.FieldValue, error) {
	fv, err := s.st.FieldValues(entity, id)
	if err != nil {
		return nil, err
	}
	for k := range fv {
		if v, ok := posted[fv[k].ID]; ok {
			fv[k].Value = v
		}
	}
	return fv, nil
}
