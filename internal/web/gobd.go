package web

import (
	"bytes"
	"errors"
	"net/http"
	"strconv"

	"billbird/internal/store"
)

// Datenexport für die Betriebsprüfung (Datenträgerüberlassung nach GoBD), je Kalenderjahr als ZIP.

func (s *Server) gobdPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	years, err := s.st.DataYears()
	if err != nil {
		return err
	}
	// vorausgewählt: das Vorjahr (übliches Prüfungsjahr), sonst das neueste Jahr
	def := years[0]
	cur, _ := strconv.Atoi(store.Today()[:4])
	for _, y := range years {
		if y == strconv.Itoa(cur-1) {
			def = y
		}
	}
	return s.render(w, rs, "gobd", Page{Title: "Datenexport für die Betriebsprüfung", Nav: "settings", Data: map[string]any{
		"Years": years, "Default": def,
	}})
}

func (s *Server) gobdDownload(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	year := r.URL.Query().Get("jahr")
	ds, err := s.st.GoBDExport(year)
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, "/gobd", "Export nicht möglich: "+ve.Msg)
		}
		return err
	}
	var buf bytes.Buffer // erst vollständig erzeugen, dann senden: kein halbes ZIP bei Fehlern
	if err := ds.Write(&buf); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "datenexport betriebsprüfung", "", 0, year)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="gobd-export-`+year+`.zip"`)
	_, err = w.Write(buf.Bytes())
	return err
}
