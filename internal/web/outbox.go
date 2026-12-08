package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"billbird/internal/store"
)

// Postausgang: alle per E-Mail versendeten Dokumente (Rechnungen, Mahnungen, Angebote), auch Fehlversuche.

var outboxTabs = []struct{ Key, Label string }{
	{"", "Alle"}, {"invoice", "Rechnungen"}, {"dunning", "Mahnungen"}, {"quote", "Angebote"}, {"failed", "Fehlgeschlagen"},
}

func (s *Server) outboxPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := r.URL.Query()
	f := store.OutboxFilter{Query: strings.TrimSpace(q.Get("q"))}
	if len(f.Query) > 200 {
		f.Query = ""
	}
	tab := q.Get("art")
	switch tab {
	case "invoice", "dunning", "quote":
		f.Kind = tab
	case "failed":
		f.Failed = true
	default:
		tab = ""
	}
	if y := q.Get("jahr"); len(y) == 4 {
		if _, err := time.Parse("2006", y); err == nil {
			f.Year = y
		}
	}
	list, err := s.st.Outbox(f)
	if err != nil {
		return err
	}
	years, err := s.st.OutboxYears()
	if err != nil {
		return err
	}
	type tabLink struct{ Key, Label, Href string }
	tabs := make([]tabLink, len(outboxTabs))
	for k, t := range outboxTabs {
		v := url.Values{}
		if t.Key != "" {
			v.Set("art", t.Key)
		}
		if f.Year != "" {
			v.Set("jahr", f.Year)
		}
		if f.Query != "" {
			v.Set("q", f.Query)
		}
		href := "/outbox"
		if len(v) > 0 {
			href += "?" + v.Encode()
		}
		tabs[k] = tabLink{t.Key, t.Label, href}
	}
	return s.render(w, rs, "outbox", Page{Title: "Postausgang", Nav: "outbox", Data: map[string]any{
		"List": list, "Tabs": tabs, "Tab": tab, "Filter": f, "Years": years, "Full": len(list) >= 500,
		"Filtered": f.Year != "" || f.Query != "",
	}})
}
