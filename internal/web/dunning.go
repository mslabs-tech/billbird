package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/invoice"
	"billbird/internal/mail"
	"billbird/internal/money"
	"billbird/internal/store"
)

// Mahnwesen: Übersicht überfälliger Rechnungen, Mahnschreiben erstellen, als PDF abrufen und versenden.

func (s *Server) dunningPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	today := store.Today()
	list, err := s.st.Overdue(today)
	if err != nil {
		return err
	}
	var sum int64
	due := 0
	for _, o := range list {
		sum += o.OpenCents()
		if o.Due {
			due++
		}
	}
	return s.render(w, rs, "dunning", Page{Title: "Mahnwesen", Nav: "dunning", Data: map[string]any{
		"List": list, "Sum": sum, "DueCount": due, "Today": today,
	}})
}

func (s *Server) dunningCreate(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/invoices/%d", id)
	if r.FormValue("back") == "dunning" {
		back = "/dunning"
	}
	level := int(formInt(r, "level"))
	if r.FormValue("level") == "" {
		level = -1
	}
	date := strings.TrimSpace(r.FormValue("issue_date"))
	if date == "" {
		date = store.Today()
	}
	d, err := s.st.CreateDunning(id, level, date, invoice.RenderDunning)
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, "Nicht erstellt: "+ve.Msg)
		}
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "mahnung erstellt", "invoice", id, fmt.Sprintf("%s %s, %s", d.Name(), inv.Number, money.EUR(d.TotalCents())))
	return s.redirect(w, r, rs, back, fmt.Sprintf("%s zu %s erstellt (%s bis %s). Jetzt als PDF ansehen oder per E-Mail senden.",
		d.Name(), inv.Number, money.EUR(d.TotalCents()), store.ReplaceDunning("{frist}", d, inv)))
}

func (s *Server) dunningPDF(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	d, err := s.st.Dunning(id)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(d.InvoiceID)
	if err != nil {
		return err
	}
	pdf, err := s.st.DunningPDF(id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/pdf")
	disp := "inline"
	if r.URL.Query().Get("download") == "1" {
		disp = "attachment"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, dunningFilename(d, inv)))
	_, err = w.Write(pdf)
	return err
}

func dunningFilename(d *store.Dunning, inv *store.Invoice) string {
	name := strings.NewReplacer(". ", "-", " ", "-").Replace(d.Name())
	return safeFilename(name + "-" + inv.Number + ".pdf")
}

// dunningMailTexts füllt Betreff und Text der Mahn-E-Mail aus den Vorlagen.
func dunningMailTexts(d *store.Dunning, inv *store.Invoice, st store.Settings) (subject, body string) {
	r := strings.NewReplacer("{firma}", st.CompanyName, "{kunde}", inv.CustName, "{ansprechpartner}", inv.CustContact)
	return r.Replace(store.ReplaceDunning(st.DunningSubject, d, inv)), r.Replace(store.ReplaceDunning(st.DunningBody, d, inv))
}

// sendDunning verschickt ein Mahnschreiben mit der Rechnung im Anhang.
func (s *Server) sendDunning(ctx context.Context, d *store.Dunning, inv *store.Invoice, env envelope, actor string) error {
	pdf, err := s.st.DunningPDF(d.ID)
	if err != nil {
		return err
	}
	invPDF, _, err := s.st.Documents(inv.ID)
	if err != nil {
		return err
	}
	st, err := s.st.Settings()
	if err != nil {
		return err
	}
	atts := []mail.Attachment{
		{Name: dunningFilename(d, inv), Mime: "application/pdf", Data: pdf},
		{Name: safeFilename(inv.Number) + ".pdf", Mime: "application/pdf", Data: invPDF},
	}
	if err := s.deliver(ctx, st, env, atts, store.EmailLog{DocKind: "dunning", InvoiceID: inv.ID, DunningID: d.ID, Actor: actor}); err != nil {
		return err
	}
	s.st.MarkDunningSent(d.ID)
	s.st.Audit(actor, "mahnung versendet", "invoice", inv.ID, d.Name()+" an "+env.recipientsText())
	return nil
}

func (s *Server) dunningSend(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	d, err := s.st.Dunning(id)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(d.InvoiceID)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/invoices/%d", inv.ID)
	env, msg := parseEnvelope(r)
	if msg != "" {
		return s.redirect(w, r, rs, back, "Nicht versendet: "+msg)
	}
	if err := s.sendDunning(r.Context(), d, inv, env, rs.user.Username); err != nil {
		return s.redirect(w, r, rs, back, "Versand fehlgeschlagen: "+err.Error())
	}
	return s.redirect(w, r, rs, back, d.Name()+" an "+env.recipientsText()+" versendet.")
}

// dunningView liefert die Mahnangaben für die Rechnungsseite.
func (s *Server) dunningView(inv *store.Invoice, st store.Settings) (map[string]any, error) {
	ds, err := s.st.Dunnings(inv.ID)
	if err != nil {
		return nil, err
	}
	v := map[string]any{"List": ds}
	if len(ds) > 0 {
		last := &ds[len(ds)-1]
		subject, body := dunningMailTexts(last, inv, st)
		v["Last"], v["MailSubject"], v["MailBody"] = last, subject, body
	}
	next := store.NextDunningLevel(ds)
	if inv.Kind == "invoice" && inv.Status == "open" && inv.OpenCents() > 0 && inv.Overdue() && next >= 0 {
		var levels []map[string]any
		for l := next; l <= store.MaxDunningLevel; l++ {
			levels = append(levels, map[string]any{"Level": l, "Name": store.DunningLevelName(l), "Fee": st.DunningFees[l]})
		}
		v["Levels"] = levels
	}
	return v, nil
}
