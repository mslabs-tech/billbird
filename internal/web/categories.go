package web

import (
	"net/http"
	"strings"

	"billbird/internal/store"
)

func (s *Server) renderCategories(w http.ResponseWriter, rs *reqState, form store.Category, errMsg string) error {
	list, err := s.st.CategoryList()
	if err != nil {
		return err
	}
	var income, expense, archived []store.Category
	for _, c := range list {
		switch {
		case c.Archived:
			archived = append(archived, c)
		case c.Kind == "income":
			income = append(income, c)
		default:
			expense = append(expense, c)
		}
	}
	return s.render(w, rs, "categories", Page{Title: "Kategorien", Nav: "settings", Error: errMsg, Data: map[string]any{
		"Income": income, "Expense": expense, "Archived": archived, "Form": form,
	}})
}

func (s *Server) categoryList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	form := store.Category{Kind: "expense", PosKey: "sonstige"}
	if k := r.URL.Query().Get("edit"); k != "" {
		c, ok := s.st.Category(k)
		if !ok {
			return notFound()
		}
		form = c
	}
	return s.renderCategories(w, rs, form, "")
}

func (s *Server) categorySave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	c := store.Category{
		Key:    r.FormValue("key"),
		Label:  r.FormValue("label"),
		Kind:   r.FormValue("kind"),
		PosKey: r.FormValue("position"),
	}
	if c.Key != "" {
		old, ok := s.st.Category(c.Key)
		if !ok {
			return notFound()
		}
		c.Kind = old.Kind
		c.Archived = old.Archived
		if v := r.FormValue("archived"); v != "" {
			c.Archived = v == "1"
		}
		if r.FormValue("label") == "" && r.FormValue("position") == "" { // nur (de)archivieren
			c.Label, c.PosKey = old.Label, old.PosKey
		}
	}
	if c.Kind == "" && c.PosKey != "" { // Art ergibt sich aus der Position
		if p, ok := store.PositionByKey(c.PosKey); ok {
			c.Kind = p.Kind
		}
	}
	isNew := c.Key == ""
	if err := s.st.SaveCategory(&c); err != nil {
		return s.renderCategories(w, rs, c, err.Error())
	}
	action := "kategorie geändert"
	if isNew {
		action = "kategorie angelegt"
	}
	s.st.Audit(rs.user.Username, action, "category", 0, c.Key+" "+c.Label)
	return s.redirect(w, r, rs, "/settings/categories", "Kategorie „"+c.Label+"“ gespeichert.")
}

func (s *Server) categoryDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	key := strings.TrimSpace(r.PathValue("key"))
	c, ok := s.st.Category(key)
	if !ok {
		return notFound()
	}
	archived, err := s.st.DeleteCategory(key)
	if err != nil {
		return err
	}
	if archived {
		s.st.Audit(rs.user.Username, "kategorie archiviert", "category", 0, key)
		return s.redirect(w, r, rs, "/settings/categories", "„"+c.Label+"“ ist in Verwendung und wurde archiviert: bestehende Buchungen behalten sie, für neue steht sie nicht mehr zur Wahl.")
	}
	s.st.Audit(rs.user.Username, "kategorie gelöscht", "category", 0, key)
	return s.redirect(w, r, rs, "/settings/categories", "„"+c.Label+"“ gelöscht.")
}
