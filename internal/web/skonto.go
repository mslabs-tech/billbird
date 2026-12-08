package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/money"
	"billbird/internal/store"
)

// Skonto: offenen Rest einer teilweise bezahlten Rechnung als Skonto ausbuchen bzw. zurücknehmen.

func (s *Server) invoiceSkonto(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/invoices/%d", id)
	d, err := s.st.ApplySkonto(id, "")
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "skonto abgezogen", "invoice", id, money.EUR(d.AmountCents))
	return s.redirect(w, r, rs, back, fmt.Sprintf("Skonto über %s abgezogen, die Rechnung ist bezahlt.", money.EUR(d.AmountCents)))
}

func (s *Server) invoiceSkontoDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/invoices/%d", id)
	if err := s.st.RemoveSkonto(id); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "skonto zurückgenommen", "invoice", id, "")
	return s.redirect(w, r, rs, back, "Skontoabzug zurückgenommen, die Rechnung ist wieder offen.")
}

// Forderungsausfall: offenen Rest ausbuchen bzw. die Ausbuchung zurücknehmen.

func (s *Server) invoiceWriteOff(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/invoices/%d", id)
	d, err := s.st.WriteOff(id, r.FormValue("date"), strings.TrimSpace(r.FormValue("note")))
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, "Ausbuchen nicht möglich: "+ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "forderungsausfall ausgebucht", "invoice", id, money.EUR(d.AmountCents)+" "+d.Note)
	return s.redirect(w, r, rs, back, fmt.Sprintf("%s als Forderungsausfall ausgebucht. Die Rechnung ist erledigt und wird nicht mehr gemahnt.", money.EUR(d.AmountCents)))
}

func (s *Server) invoiceWriteOffDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/invoices/%d", id)
	if err := s.st.RemoveWriteOff(id); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "forderungsausfall zurückgenommen", "invoice", id, "")
	return s.redirect(w, r, rs, back, "Ausbuchung zurückgenommen, die Rechnung ist wieder offen.")
}
