package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/money"
	"billbird/internal/store"
)

// Artikelstamm: Vorlagen für Positionen, im Positionsformular über „Artikel einfügen“ wählbar.

func (s *Server) articleList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := r.URL.Query().Get("q")
	all := r.URL.Query().Get("archiv") == "1"
	list, err := s.st.Articles(all, q)
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	return s.render(w, rs, "articles", Page{Title: "Artikel", Nav: "articles", Data: map[string]any{
		"List": list, "Q": q, "All": all, "Small": settings.SmallBusiness}})
}

func (s *Server) renderArticle(w http.ResponseWriter, rs *reqState, a *store.Article, errMsg string) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	title := "Neuer Artikel"
	if a.ID > 0 {
		title = a.Name
	}
	return s.render(w, rs, "article", Page{Title: title, Nav: "articles", Error: errMsg, Data: map[string]any{"A": a, "S": settings}})
}

func (s *Server) articleForm(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	a := &store.Article{RateBP: settings.DefaultTaxRateBP, Unit: "Stück", PriceGross: settings.SmallBusiness}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if a, err = s.st.Article(id); err != nil {
			return err
		}
	}
	return s.renderArticle(w, rs, a, "")
}

func (s *Server) articleSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	a := &store.Article{}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if a, err = s.st.Article(id); err != nil {
			return err
		}
	}
	a.Number, a.Name, a.Unit = r.FormValue("number"), r.FormValue("name"), r.FormValue("unit")
	a.Description = strings.TrimSpace(r.FormValue("description"))
	a.Archived = r.FormValue("archived") == "1"
	a.PriceGross = r.FormValue("price_gross") == "1" || settings.SmallBusiness
	if a.PriceCents, err = money.Parse(strings.TrimSpace(r.FormValue("price")), 2); err != nil {
		return s.renderArticle(w, rs, a, "Preis ungültig (höchstens zwei Nachkommastellen).")
	}
	a.RateBP = settings.DefaultTaxRateBP
	if v := strings.TrimSpace(r.FormValue("rate")); v != "" && !settings.SmallBusiness {
		if a.RateBP, err = money.Parse(v, 2); err != nil {
			return s.renderArticle(w, rs, a, "Steuersatz ungültig.")
		}
	}
	if err := s.st.SaveArticle(a); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.renderArticle(w, rs, a, ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "artikel gespeichert", "article", a.ID, a.Name+" "+money.EUR(a.PriceCents))
	return s.redirect(w, r, rs, "/articles", fmt.Sprintf("Artikel „%s“ gespeichert.", a.Name))
}

func (s *Server) articleDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	a, err := s.st.Article(id)
	if err != nil {
		return err
	}
	if err := s.st.DeleteArticle(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "artikel gelöscht", "article", id, a.Name)
	return s.redirect(w, r, rs, "/articles", fmt.Sprintf("Artikel „%s“ gelöscht. Bestehende Rechnungen und Angebote bleiben unverändert.", a.Name))
}
