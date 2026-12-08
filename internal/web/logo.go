package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"billbird/internal/store"
)

// Firmenlogo: Hochladen, Anzeigen (nur angemeldet) und Entfernen in den Einstellungen.

func (s *Server) logoUpload(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	f, _, err := r.FormFile("file")
	if err != nil {
		return s.redirect(w, r, rs, "/settings#logo", "Bitte eine Bilddatei auswählen.")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, store.MaxLogoBytes+1))
	if err != nil {
		return err
	}
	l, err := s.st.SaveLogo(data)
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, "/settings#logo", ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "logo gespeichert", "settings", 0, fmt.Sprintf("%d×%d Pixel", l.Width, l.Height))
	return s.redirect(w, r, rs, "/settings#logo", "Logo gespeichert. Es erscheint auf allen künftigen Rechnungen, Angeboten und Mahnungen.")
}

func (s *Server) logoDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	if err := s.st.DeleteLogo(); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "logo entfernt", "settings", 0, "")
	return s.redirect(w, r, rs, "/settings#logo", "Logo entfernt. Bereits festgeschriebene Dokumente behalten es.")
}

func (s *Server) logoImage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	set, err := s.st.Settings()
	if err != nil {
		return err
	}
	if set.Logo == nil {
		return store.ErrNotFound
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, err = w.Write(set.Logo.PNG)
	return err
}
