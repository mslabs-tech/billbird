package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"billbird/internal/money"
	"billbird/internal/store"
)

// parsePercent liest einen Rabatt in Prozent (höchstens zwei Nachkommastellen) als Basispunkte; leer = 0.
func parsePercent(v string) (int64, error) {
	v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "%"))
	if v == "" {
		return 0, nil
	}
	bp, err := money.Parse(v, 2)
	if err != nil || bp < 0 || bp > 10000 {
		return 0, errors.New("muss zwischen 0 und 100 % liegen (höchstens zwei Nachkommastellen)")
	}
	return bp, nil
}

// parseItems liest Rechnungspositionen aus einem Formular.
func parseItems(r *http.Request, settings store.Settings) ([]store.Item, []string) {
	desc, qty, unit, price, rate, disc := r.Form["item_desc"], r.Form["item_qty"], r.Form["item_unit"], r.Form["item_price"], r.Form["item_rate"], r.Form["item_disc"]
	at := func(a []string, i int) string {
		if i < len(a) {
			return strings.TrimSpace(a[i])
		}
		return ""
	}
	var items []store.Item
	var errs []string
	for i := range desc {
		d := at(desc, i)
		if d == "" && at(price, i) == "" {
			continue
		}
		it := store.Item{Description: d, Unit: at(unit, i), RateBP: settings.DefaultTaxRateBP}
		q := at(qty, i)
		if q == "" {
			q = "1"
		}
		var err error
		if it.QtyMilli, err = money.Parse(q, 3); err != nil {
			errs = append(errs, fmt.Sprintf("Position %d: Menge %q ungültig", i+1, q))
		}
		if it.PriceCents, err = money.Parse(at(price, i), 2); err != nil {
			errs = append(errs, fmt.Sprintf("Position %d: Preis ungültig", i+1))
		}
		if rv := at(rate, i); rv != "" {
			if it.RateBP, err = money.Parse(rv, 2); err != nil || it.RateBP < 0 || it.RateBP > 10000 {
				errs = append(errs, fmt.Sprintf("Position %d: Steuersatz ungültig", i+1))
			}
		}
		if d == "" {
			errs = append(errs, fmt.Sprintf("Position %d: Beschreibung fehlt", i+1))
		}
		if it.DiscountBP, err = parsePercent(at(disc, i)); err != nil {
			errs = append(errs, fmt.Sprintf("Position %d: Rabatt %s", i+1, err.Error()))
		}
		if settings.SmallBusiness {
			it.RateBP = 0
		}
		it.NetCents = it.LineAmount()
		items = append(items, it)
	}
	return items, errs
}

func (s *Server) recurringList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	list, err := s.st.RecurringList()
	if err != nil {
		return err
	}
	type row struct {
		store.Recurring
		NetCents, GrossCents int64
	}
	var rows []row
	for _, rc := range list {
		inv := store.Invoice{Items: rc.Items, DiscountBP: rc.DiscountBP}
		inv.Recalc()
		rows = append(rows, row{rc, inv.NetCents, inv.GrossCents})
	}
	return s.render(w, rs, "recurring_list", Page{Title: "Wiederkehrende Rechnungen", Nav: "recurring", Data: map[string]any{
		"List": rows, "MailOK": s.cfg.Mail.Enabled(), "Today": store.Today(),
	}})
}

func (s *Server) recurringForm(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	rc := &store.Recurring{Active: true, IntervalMonths: 1, Period: "current", AutoFinalize: true,
		Intro: settings.IntroText, Closing: settings.ClosingText, NextDate: firstOfNextMonth()}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if rc, err = s.st.Recurring(id); err != nil {
			return err
		}
	} else if cid := formInt(r, "customer"); cid > 0 {
		rc.CustomerID = cid
	}
	return s.renderRecurring(w, rs, rc, settings, "")
}

func firstOfNextMonth() string {
	now := time.Now().In(store.Loc)
	return time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, store.Loc).Format("2006-01-02")
}

func (s *Server) renderRecurring(w http.ResponseWriter, rs *reqState, rc *store.Recurring, settings store.Settings, errMsg string) error {
	custs, err := s.st.Customers(false, "")
	if err != nil {
		return err
	}
	var invoices []store.Invoice
	if rc.ID > 0 {
		all, err := s.st.Invoices(store.InvoiceFilter{})
		if err != nil {
			return err
		}
		for _, i := range all {
			if i.RecurringID == rc.ID {
				invoices = append(invoices, i)
			}
		}
	}
	inv := store.Invoice{Items: rc.Items, SmallBusiness: settings.SmallBusiness, DiscountBP: rc.DiscountBP}
	inv.Recalc()
	return s.render(w, rs, "recurring", Page{Title: "Wiederkehrende Rechnung", Nav: "recurring", Error: errMsg, Data: map[string]any{
		"R": rc, "Customers": custs, "Settings": settings, "Inv": inv, "Invoices": invoices, "MailOK": s.cfg.Mail.Enabled(),
	}})
}

func (s *Server) recurringSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	rc := &store.Recurring{}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if rc, err = s.st.Recurring(id); err != nil {
			return err
		}
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	rc.Name, rc.Subject, rc.Category = f("name"), f("subject"), f("category")
	rc.Intro, rc.Closing = r.FormValue("intro"), r.FormValue("closing")
	rc.CustomerID = formInt(r, "customer_id")
	rc.IntervalMonths = int(formInt(r, "interval_months"))
	rc.NextDate, rc.EndDate = formDate(r, "next_date"), formDate(r, "end_date")
	rc.Period = f("period")
	if rc.Period != "current" && rc.Period != "previous" {
		rc.Period = "none"
	}
	rc.Active = r.FormValue("active") == "1"
	rc.AutoFinalize = r.FormValue("auto_finalize") == "1"
	rc.AutoSend = r.FormValue("auto_send") == "1"
	items, errs := parseItems(r, settings)
	rc.Items = items
	if rc.DiscountBP, err = parsePercent(r.FormValue("discount")); err != nil {
		errs = append(errs, "Rabatt auf die Gesamtsumme: "+err.Error())
	}
	if len(errs) > 0 {
		return s.renderRecurring(w, rs, rc, settings, strings.Join(errs, "; "))
	}
	if err := s.st.SaveRecurring(rc); err != nil {
		return s.renderRecurring(w, rs, rc, settings, err.Error())
	}
	s.st.Audit(rs.user.Username, "vorlage gespeichert", "recurring", rc.ID, rc.Name)
	return s.redirect(w, r, rs, "/recurring", "Vorlage gespeichert. Nächste Rechnung am "+germanDate(rc.NextDate)+".")
}

func (s *Server) recurringDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteRecurring(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "vorlage gelöscht", "recurring", id, "")
	return s.redirect(w, r, rs, "/recurring", "Vorlage gelöscht. Bereits erstellte Rechnungen bleiben erhalten.")
}

func (s *Server) recurringRun(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	res := s.runRecurring(r.Context(), rs.user.Username)
	return s.redirect(w, r, rs, "/recurring", res)
}

func germanDate(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.Format("02.01.2006")
}

// runRecurring erzeugt alle fälligen Rechnungen. Fällig ist eine Vorlage,
// wenn ihr nächstes Datum heute oder früher ist; verpasste Termine werden
// nachgeholt. Je Vorlage und Termin entsteht höchstens eine Rechnung.
func (s *Server) runRecurring(ctx context.Context, actor string) string {
	s.procMu.Lock()
	defer s.procMu.Unlock()
	list, err := s.st.RecurringList()
	if err != nil {
		return "Fehler: " + err.Error()
	}
	settings, err := s.st.Settings()
	if err != nil {
		return "Fehler: " + err.Error()
	}
	today := store.Today()
	created, sent := 0, 0
	var problems []string
	for k := range list {
		rc := &list[k]
		if !rc.Active {
			continue
		}
		for n := 0; n < 24 && rc.Active && rc.NextDate <= today; n++ {
			if rc.EndDate != "" && rc.NextDate > rc.EndDate {
				rc.Active = false
				s.st.AdvanceRecurring(rc.ID, rc.NextDate, false, "")
				break
			}
			msg, made, mailed, queued, err := s.createFromTemplate(ctx, rc, settings, actor)
			if err != nil {
				s.st.SetRecurringError(rc.ID, err.Error())
				problems = append(problems, rc.Name+": "+err.Error())
				slog.Error("wiederkehrende rechnung", "vorlage", rc.Name, "err", err)
				break
			}
			if made {
				created++
			}
			if mailed {
				sent++
			}
			d, _ := time.ParseInLocation("2006-01-02", rc.NextDate, store.Loc)
			rc.NextDate = d.AddDate(0, rc.IntervalMonths, 0).Format("2006-01-02")
			if rc.EndDate != "" && rc.NextDate > rc.EndDate {
				rc.Active = false
			}
			lastErr := msg
			if queued {
				lastErr = "" // steht schon als „nicht versendet“ in den Hinweisen, nicht doppelt bei der Vorlage
			}
			s.st.AdvanceRecurring(rc.ID, rc.NextDate, rc.Active, lastErr)
			if msg != "" {
				problems = append(problems, rc.Name+": "+msg)
			}
		}
	}
	out := fmt.Sprintf("%d wiederkehrende Rechnung(en) erstellt, %d versendet.", created, sent)
	if len(problems) > 0 {
		out += " Hinweise: " + strings.Join(problems, " · ")
	}
	return out
}

// createFromTemplate legt die Rechnung für den aktuellen Termin einer Vorlage an.
// msg enthält einen Hinweis, der den Lauf nicht abbricht (z. B. Versand fehlgeschlagen);
// queued: die Rechnung wurde nicht versendet und steht dafür in pending_sends.
func (s *Server) createFromTemplate(ctx context.Context, rc *store.Recurring, settings store.Settings, actor string) (msg string, made, mailed, queued bool, err error) {
	if _, err := s.st.InvoiceForPeriod(rc.ID, rc.NextDate); err == nil {
		return "", false, false, false, nil // schon erzeugt (z. B. nach Absturz)
	}
	c, err := s.st.Customer(rc.CustomerID)
	if err != nil {
		return "", false, false, false, err
	}
	due, _ := time.ParseInLocation("2006-01-02", rc.NextDate, store.Loc)
	repl := []string{"{jahr}", due.Format("2006")}
	inv := s.newDraft(settings)
	inv.ApplyCustomer(c)
	inv.ApplyTerms(store.TermsFor(c, settings))
	inv.Source, inv.RecurringID, inv.RecurringPeriod = "recurring", rc.ID, rc.NextDate
	inv.Category = rc.Category
	if inv.Category == "" {
		inv.Category = s.st.CustomerCategory(rc.CustomerID)
	}
	inv.IssueDate = store.Today()
	if from, to, ok := rc.ServicePeriod(due); ok {
		inv.ServiceFrom, inv.ServiceTo = from.Format("2006-01-02"), to.Format("2006-01-02")
		repl = append(repl, "{monat}", monthNames[from.Month()-1]+" "+from.Format("2006"),
			"{zeitraum}", from.Format("02.01.2006")+" – "+to.Format("02.01.2006"),
			"{quartal}", fmt.Sprintf("Q%d/%d", (int(from.Month())-1)/3+1, from.Year()))
	} else {
		repl = append(repl, "{monat}", monthNames[due.Month()-1]+" "+due.Format("2006"), "{zeitraum}", "", "{quartal}", "")
	}
	r := strings.NewReplacer(repl...)
	inv.Subject, inv.Intro, inv.Closing = r.Replace(rc.Subject), r.Replace(rc.Intro), r.Replace(rc.Closing)
	inv.DiscountBP = rc.DiscountBP
	for _, it := range rc.Items {
		it.ID = 0
		it.Description = r.Replace(it.Description)
		inv.Items = append(inv.Items, it)
	}
	if err := s.st.CreateDraft(inv); err != nil {
		return "", false, false, false, err
	}
	s.st.Audit(actor, "rechnung aus vorlage", "invoice", inv.ID, rc.Name+" "+rc.NextDate)
	if !rc.AutoFinalize {
		return "", true, false, false, nil
	}
	fin, err := s.finalize(inv.ID, actor)
	if err != nil {
		return "Entwurf angelegt, Festschreiben fehlgeschlagen: " + err.Error(), true, false, false, nil
	}
	if !rc.AutoSend {
		return "", true, false, false, nil
	}
	if problem := s.mailToCustomer(ctx, fin, settings, actor); problem != "" {
		// steht als Hinweis „nicht versendet“ in der Übersicht, bis die Rechnung versendet ist
		if err := s.st.AddPendingSend(fin.ID, problem); err != nil {
			return "", true, false, false, err
		}
		return "Rechnung " + fin.Number + " nicht versendet: " + problem, true, false, true, nil
	}
	return "", true, true, false, nil
}
