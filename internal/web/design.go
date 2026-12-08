package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"billbird/internal/invoice"
	"billbird/internal/store"
)

// Gestaltung: Briefpapier und eigene Schriften hochladen, ansehen (nur angemeldet) und entfernen.

var designLabels = map[string]string{
	store.LetterheadFirst:  "Briefpapier erste Seite",
	store.LetterheadFollow: "Briefpapier Folgeseiten",
	store.FontRegular:      "Schrift normal",
	store.FontBold:         "Schrift fett",
}

func (s *Server) designUpload(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	name := r.PathValue("name")
	label, ok := designLabels[name]
	if !ok {
		return store.ErrNotFound
	}
	back := "/settings#gestaltung"
	f, _, err := r.FormFile("file")
	if err != nil {
		return s.redirect(w, r, rs, back, "Bitte eine Datei auswählen.")
	}
	defer f.Close()
	limit := int64(store.MaxLetterheadBytes)
	if name == store.FontRegular || name == store.FontBold {
		limit = store.MaxFontBytes
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return err
	}
	var a *store.DesignAsset
	var detail string
	switch name {
	case store.LetterheadFirst, store.LetterheadFollow:
		a, err = store.NormalizeLetterhead(data)
		if err == nil {
			detail = fmt.Sprintf("%d×%d Pixel", a.Width, a.Height)
		}
	default:
		var font string
		if font, err = store.CheckFont(data); err == nil {
			if perr := invoice.CheckFontPDF(data); perr != nil {
				err = store.ValidationError{Msg: "Die Schrift lässt sich nicht in PDFs einbetten. Bitte eine andere TrueType-Datei wählen."}
			} else {
				a = &store.DesignAsset{Data: data, Mime: "font/ttf", Label: font}
				detail = font
			}
		}
	}
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, label+": "+ve.Msg)
		}
		return err
	}
	a.Name = name
	if err := s.st.SaveDesignAsset(a); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "gestaltung gespeichert", "settings", 0, label+", "+detail)
	msg := label + " gespeichert. Es wirkt auf alle künftigen Rechnungen, Angebote und Mahnungen."
	if name == store.FontRegular {
		msg += " Damit sie verwendet wird, unter Schrift „eigene Schrift“ wählen und speichern."
	}
	return s.redirect(w, r, rs, back, msg)
}

func (s *Server) designDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	name := r.PathValue("name")
	label, ok := designLabels[name]
	if !ok {
		return store.ErrNotFound
	}
	if err := s.st.DeleteDesignAsset(name); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "gestaltung entfernt", "settings", 0, label)
	msg := label + " entfernt. Bereits festgeschriebene Dokumente behalten es."
	if name == store.FontRegular {
		if set, err := s.st.Settings(); err == nil && set.Font == "custom" {
			msg += " Bis eine neue Schrift hochgeladen ist, nutzen Dokumente die Standardschrift."
		}
	}
	return s.redirect(w, r, rs, "/settings#gestaltung", msg)
}

// designImage zeigt ein Briefpapier (Vorschau in den Einstellungen).
func (s *Server) designImage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	name := r.PathValue("name")
	if name != store.LetterheadFirst && name != store.LetterheadFollow {
		return store.ErrNotFound
	}
	a, err := s.st.DesignAssetData(name)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", a.Mime)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, err = w.Write(a.Data)
	return err
}
