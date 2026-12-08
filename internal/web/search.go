package web

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"billbird/internal/store"
)

// Schnellsuche über Kunden, Rechnungen, Angebote, Belege, Bankumsätze, Artikel und Projekte.
// Eine Nummer, die genau einen Datensatz trifft (z. B. „RE-2026-0042“), öffnet ihn direkt.
func (s *Server) searchPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	data := map[string]any{"Q": q}
	page := Page{Title: "Suche", Nav: "search", Data: data}
	switch n := utf8.RuneCountInString(q); {
	case n == 0:
		return s.render(w, rs, "search", page)
	case n < 2:
		page.Error = "Bitte mindestens 2 Zeichen eingeben."
		return s.render(w, rs, "search", page)
	case n > 200:
		page.Error = "Der Suchbegriff ist zu lang (höchstens 200 Zeichen)."
		return s.render(w, rs, "search", page)
	}
	res, err := s.st.Search(q)
	if err != nil {
		return err
	}
	if to := exactNumberHit(res, q); to != "" && r.URL.Query().Get("alle") == "" {
		http.Redirect(w, r, to, http.StatusSeeOther)
		return nil
	}
	data["R"] = res
	return s.render(w, rs, "search", page)
}

// exactNumberHit liefert die Adresse des einzigen Datensatzes, dessen Nummer q genau entspricht.
func exactNumberHit(res *store.SearchResult, q string) string {
	var hits []string
	add := func(number, href string) {
		if number != "" && strings.EqualFold(number, q) {
			hits = append(hits, href)
		}
	}
	for _, c := range res.Customers {
		add(c.Number, fmt.Sprintf("/customers/%d", c.ID))
	}
	for _, x := range res.Suppliers {
		add(x.Number, fmt.Sprintf("/suppliers/%d", x.ID))
	}
	for _, i := range res.Invoices {
		add(i.Number, fmt.Sprintf("/invoices/%d", i.ID))
	}
	for _, x := range res.Quotes {
		add(x.Number, fmt.Sprintf("/quotes/%d", x.ID))
	}
	for _, x := range res.Receipts {
		add(x.Number, fmt.Sprintf("/receipts/%d", x.ID))
	}
	for _, a := range res.Articles {
		add(a.Number, fmt.Sprintf("/articles/%d", a.ID))
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}
