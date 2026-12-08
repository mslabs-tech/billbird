package web

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"billbird/internal/auth"
	"billbird/internal/store"
)

// Kundenportal: Kunden rufen ihre Dokumente über einen geheimen Link ohne Anmeldung ab (siehe store/portal.go).
// Öffentlich sind nur GET /p/{token} und die Downloads darunter; Anlegen und Widerrufen nur mit Anmeldung.

// portalTokenRe: 32 Zufallsbytes, base64url ohne Auffüllung (auth.RandomToken(32)).
var portalTokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// portalURL baut die öffentliche Adresse eines Links. Ohne ERP_BASE_URL nur mit Anfrage (Adresse aus dem Host).
func (s *Server) portalURL(r *http.Request, token string) (string, error) {
	base := s.cfg.BaseURL
	if base == "" {
		if r == nil {
			return "", errors.New("für Links in E-Mails muss ERP_BASE_URL gesetzt sein (öffentliche Adresse von Billbird)")
		}
		scheme := "https"
		if r.TLS == nil && !s.cfg.SecureCookies {
			scheme = "http"
		}
		base = scheme + "://" + r.Host
	}
	return base + "/p/" + token, nil
}

// newPortalLink erzeugt einen Link und liefert seine Adresse (das Token wird nur hier einmal sichtbar).
func (s *Server) newPortalLink(r *http.Request, kind string, target int64, expires, actor string) (string, *store.PortalLink, error) {
	token := auth.RandomToken(32)
	url, err := s.portalURL(r, token)
	if err != nil {
		return "", nil, err
	}
	l, err := s.st.CreatePortalLink(kind, target, expires, hashToken(token), actor)
	if err != nil {
		return "", nil, err
	}
	s.st.Audit(actor, "portal-link erzeugt", kind, target, fmt.Sprintf("Link %d", l.ID))
	return url, l, nil
}

// fillPortalLink ersetzt {link} im E-Mail-Text durch einen neuen Link zum Dokument. revoke nimmt ihn zurück,
// falls der Versand scheitert.
func (s *Server) fillPortalLink(env *envelope, entry store.EmailLog) (revoke func(), err error) {
	revoke = func() {}
	if !strings.Contains(env.Body, "{link}") {
		return revoke, nil
	}
	kind, target := entry.DocKind, entry.InvoiceID
	switch kind {
	case store.PortalQuote:
		target = entry.QuoteID
	case store.PortalDunning:
		target = entry.DunningID
	}
	url, l, err := s.newPortalLink(nil, kind, target, "", entry.Actor)
	if err != nil {
		return revoke, fmt.Errorf("Link für {link} nicht erzeugt: %w", err)
	}
	env.Body = strings.ReplaceAll(env.Body, "{link}", url)
	return func() { s.st.RevokePortalLink(l.ID) }, nil
}

// logPath kürzt geheime Portal-Links für das Zugriffsprotokoll.
func logPath(p string) string {
	if p == "/p" || strings.HasPrefix(p, "/p/") {
		return "/p/…"
	}
	return p
}

// ---------- Verwaltung (mit Anmeldung) ----------

func (s *Server) portalPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	all := r.URL.Query().Get("alle") == "1"
	links, err := s.st.PortalLinks(store.PortalLinkFilter{ActiveOnly: !all})
	if err != nil {
		return err
	}
	return s.render(w, rs, "portal", Page{Title: "Kundenportal", Nav: "customers", Data: map[string]any{
		"Links": links, "All": all, "Today": store.Today(), "BaseURL": s.cfg.BaseURL != "",
	}})
}

// localBack: Rücksprung nur auf eigene Seiten.
func localBack(v, def string) string {
	if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") && !strings.Contains(v, `\`) {
		return v
	}
	return def
}

func (s *Server) portalCreate(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	kind := r.FormValue("kind")
	target, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	back := localBack(r.FormValue("back"), "/portal")
	url, l, err := s.newPortalLink(r, kind, target, strings.TrimSpace(r.FormValue("expires")), rs.user.Username)
	if err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, "Link nicht erzeugt: "+ve.Msg)
		}
		return err
	}
	return s.render(w, rs, "portal_new", Page{Title: "Link erzeugt", Nav: "customers", Data: map[string]any{
		"URL": url, "L": l, "Back": back, "BaseURL": s.cfg.BaseURL != "",
	}})
}

func (s *Server) portalRevoke(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	l, err := s.st.RevokePortalLink(id)
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "portal-link widerrufen", l.Kind, l.TargetID, fmt.Sprintf("Link %d", l.ID))
	return s.redirect(w, r, rs, localBack(r.FormValue("back"), "/portal"), "Link widerrufen – er funktioniert nicht mehr.")
}

func (s *Server) portalRevokeAll(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	n, err := s.st.RevokeAllPortalLinks()
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "alle portal-links widerrufen", "", 0, strconv.FormatInt(n, 10))
	return s.redirect(w, r, rs, "/portal", fmt.Sprintf("%d Link(s) widerrufen.", n))
}

// ---------- öffentlich (ohne Anmeldung) ----------

// portalPublic prüft das Token und ruft h mit dem Link auf. Unbekannte, widerrufene und abgelaufene Links
// sehen gleich aus (404) und zählen als Fehlversuch für die IP-Sperre.
func (s *Server) portalPublic(h func(w http.ResponseWriter, r *http.Request, l *store.PortalLink, docs *store.PortalDocs) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Robots-Tag", "noindex, nofollow")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Cache-Control", "no-store")
		ip := s.clientIP(r)
		if s.portalLimiter.blocked(ip, "") {
			http.Error(w, "Zu viele ungültige Aufrufe – bitte später erneut versuchen.", http.StatusTooManyRequests)
			return
		}
		token := r.PathValue("token")
		var l *store.PortalLink
		var err error
		if portalTokenRe.MatchString(token) {
			l, err = s.st.PortalLinkByHash(hashToken(token))
		} else {
			err = store.ErrNotFound
		}
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				s.portalLimiter.fail(ip, "")
				s.renderPortalGone(w)
				return
			}
			http.Error(w, "Interner Fehler", http.StatusInternalServerError)
			return
		}
		docs, err := s.st.PortalDocuments(l)
		if err == nil {
			err = h(w, r, l, docs)
		}
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "Nicht gefunden", http.StatusNotFound)
				return
			}
			http.Error(w, "Interner Fehler", http.StatusInternalServerError)
		}
	}
}

func (s *Server) renderPortalGone(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNotFound)
	s.render(w, nil, "portal_public", Page{Title: "Link ungültig", Data: map[string]any{"Gone": true}})
}

func (s *Server) portalView(w http.ResponseWriter, r *http.Request, l *store.PortalLink, docs *store.PortalDocs) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	s.st.TouchPortalLink(l.ID)
	pay := map[int64]*portalPay{}
	for k := range docs.Invoices {
		if p := s.portalPayment(&docs.Invoices[k], settings); p != nil {
			pay[docs.Invoices[k].ID] = p
		}
	}
	return s.render(w, nil, "portal_public", Page{Title: "Dokumente – " + settings.CompanyName, Data: map[string]any{
		"S": settings, "L": l, "Docs": docs, "Token": r.PathValue("token"), "Pay": pay,
	}})
}

// portalFile liefert ein Dokument, das zum Link gehört: /p/{token}/{art}/{id}/{datei}.
func (s *Server) portalFile(w http.ResponseWriter, r *http.Request, l *store.PortalLink, docs *store.PortalDocs) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return store.ErrNotFound
	}
	art, file := r.PathValue("art"), r.PathValue("file")
	var data []byte
	var name, mime, entity string
	switch {
	case art == "rechnung" && file == "girocode":
		for k := range docs.Invoices {
			if docs.Invoices[k].ID == id {
				return s.portalGiroCode(w, &docs.Invoices[k])
			}
		}
		return store.ErrNotFound
	case art == "rechnung" && (file == "pdf" || file == "xml"):
		var inv *store.Invoice
		for k := range docs.Invoices {
			if docs.Invoices[k].ID == id {
				inv = &docs.Invoices[k]
			}
		}
		if inv == nil {
			return store.ErrNotFound
		}
		pdf, xml, err := s.st.Documents(id)
		if err != nil {
			return err
		}
		data, name, mime, entity = pdf, safeFilename(inv.Number)+".pdf", "application/pdf", "invoice"
		if file == "xml" {
			data, name, mime = xml, safeFilename(inv.Number)+".xml", "application/xml"
		}
	case art == "rechnung" && file == "stundennachweis":
		found := false
		var number string
		for k := range docs.Invoices {
			if docs.Invoices[k].ID == id {
				found, number = true, docs.Invoices[k].Number
			}
		}
		if !found {
			return store.ErrNotFound
		}
		if data, err = s.st.TimesheetPDF(id); err != nil {
			return err
		}
		name, mime, entity = "Stundennachweis-"+safeFilename(number)+".pdf", "application/pdf", "invoice"
	case art == "angebot" && file == "pdf":
		var q *store.Quote
		for k := range docs.Quotes {
			if docs.Quotes[k].ID == id {
				q = &docs.Quotes[k]
			}
		}
		if q == nil {
			return store.ErrNotFound
		}
		if data, err = s.st.QuotePDF(id); err != nil {
			return err
		}
		name, mime, entity = safeFilename(q.Number)+".pdf", "application/pdf", "quote"
	case art == "mahnung" && file == "pdf":
		var d *store.DunningDoc
		for k := range docs.Dunnings {
			if docs.Dunnings[k].ID == id {
				d = &docs.Dunnings[k]
			}
		}
		if d == nil {
			return store.ErrNotFound
		}
		if data, err = s.st.DunningPDF(id); err != nil {
			return err
		}
		name, mime, entity = safeFilename(strings.ReplaceAll(d.Name(), " ", "-")+"-"+d.InvoiceNumber)+".pdf", "application/pdf", "dunning"
	default:
		return store.ErrNotFound
	}
	if len(data) == 0 {
		return store.ErrNotFound
	}
	s.st.TouchPortalLink(l.ID)
	s.st.Audit("portal", "dokument abgerufen", entity, id, fmt.Sprintf("Link %d, %s", l.ID, name))
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, err = w.Write(data)
	return err
}
