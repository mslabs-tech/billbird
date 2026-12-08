package web

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/invoice"
	"billbird/internal/mail"
	"billbird/internal/money"
	"billbird/internal/store"
)

// Angebote: Liste, Entwurf bearbeiten, ausstellen, Status, in Rechnung umwandeln, PDF, Versand, CSV.

var quoteTabs = []struct{ Key, Label string }{
	{"", "Alle"}, {"draft", "Entwürfe"}, {"open", "Offen"}, {"expired", "Abgelaufen"},
	{"accepted", "Angenommen"}, {"declined", "Abgelehnt"}, {"invoiced", "Berechnet"},
}

func quoteFilter(r *http.Request) store.QuoteFilter {
	f := store.QuoteFilter{Status: r.URL.Query().Get("status"), Year: r.URL.Query().Get("jahr")}
	ok := false
	for _, t := range quoteTabs {
		ok = ok || t.Key == f.Status
	}
	if !ok {
		f.Status = ""
	}
	if len(f.Year) != 4 || strings.Trim(f.Year, "0123456789") != "" {
		f.Year = ""
	}
	return f
}

func (s *Server) quoteList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	f := quoteFilter(r)
	list, err := s.st.Quotes(f)
	if err != nil {
		return err
	}
	var sum int64
	for _, q := range list {
		sum += q.GrossCents
	}
	return s.render(w, rs, "quotes", Page{Title: "Angebote", Nav: "quotes", Data: map[string]any{
		"List": list, "Filter": f, "Tabs": quoteTabs, "Sum": sum,
	}})
}

func (s *Server) quoteExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	list, err := s.st.Quotes(quoteFilter(r))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="angebote.csv"`)
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Nummer", "Datum", "Gültig bis", "Kunde", "Betreff", "Netto", "USt", "Brutto", "Status", "Rechnung"})
	for _, q := range list {
		status := store.QuoteStatusLabel(q.Status)
		if q.Expired() {
			status = "abgelaufen"
		}
		cw.Write([]string{q.Number, q.IssueDate, q.ValidUntil, csvSafe(q.CustName), csvSafe(q.Subject),
			money.Format(q.NetCents, 2), money.Format(q.TaxCents, 2), money.Format(q.GrossCents, 2), status, q.InvoiceNumber})
	}
	cw.Flush()
	return cw.Error()
}

type quoteForm struct {
	Inv       *store.Quote
	Customers []store.Customer
	Settings  store.Settings
	Templates []store.DocTemplate // Textvorlagen für Angebote
	Project   int64               // ausgewähltes Projekt
}

func (s *Server) renderQuoteForm(w http.ResponseWriter, rs *reqState, q *store.Quote, errMsg string) error {
	custs, err := s.st.Customers(false, "")
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	title := "Neues Angebot"
	if q.ID > 0 {
		title = "Angebotsentwurf"
	}
	tpls, err := s.st.DocTemplates("quote")
	if err != nil {
		return err
	}
	return s.render(w, rs, "quote_edit", Page{Title: title, Nav: "quotes", Error: errMsg, Data: quoteForm{Inv: q, Customers: custs, Settings: settings, Templates: tpls,
		Project: s.formProject(rs, "quote", q.ID)}})
}

func newQuote(settings store.Settings) *store.Quote {
	q := &store.Quote{}
	q.Kind, q.Currency = "quote", "EUR"
	q.SmallBusiness, q.Intro, q.Closing = settings.SmallBusiness, settings.QuoteIntro, settings.QuoteClosing
	return q
}

func (s *Server) quoteNew(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	q := newQuote(settings)
	takeProject(r, rs, "projekt")
	if id := formInt(r, "customer"); id > 0 {
		if c, err := s.st.Customer(id); err == nil {
			q.ApplyCustomer(c)
		}
	}
	if err := s.applyDocTemplate(r, "quote", &q.Invoice); err != nil {
		return err
	}
	return s.renderQuoteForm(w, rs, q, "")
}

func (s *Server) quoteSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	q := newQuote(settings)
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if q, err = s.st.Quote(id); err != nil {
			return err
		}
		if q.FinalizedAt != "" {
			return badRequest("Das Angebot ist schon ausgestellt.")
		}
	}
	takeProject(r, rs, "project")
	// Kopf und Positionen wie bei der Rechnung; „Fällig am“ ist hier „Gültig bis“
	if err := s.invoiceFromForm(r, &q.Invoice); err != nil {
		var he httpError
		if errors.As(err, &he) {
			return s.renderQuoteForm(w, rs, q, he.msg)
		}
		return err
	}
	q.Kind = "quote"
	q.ValidUntil, q.DueDate = formDate(r, "valid_until"), ""
	if err := s.st.SaveQuoteDraft(q); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.renderQuoteForm(w, rs, q, ve.Msg)
		}
		return err
	}
	if err := s.saveDocProject(r, "quote", q.ID); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "angebot gespeichert", "quote", q.ID, money.EUR(q.GrossCents))
	if r.FormValue("action") == "issue" {
		return s.issueAndRedirect(w, r, rs, q.ID)
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/quotes/%d", q.ID), "Entwurf gespeichert.")
}

func (s *Server) issueAndRedirect(w http.ResponseWriter, r *http.Request, rs *reqState, id int64) error {
	back := fmt.Sprintf("/quotes/%d", id)
	q, err := s.st.IssueQuote(id, invoice.RenderQuote)
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, "Nicht ausgestellt: "+ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "angebot ausgestellt", "quote", id, q.Number)
	return s.redirect(w, r, rs, back, fmt.Sprintf("Angebot %s ausgestellt (gültig bis %s).", q.Number, invoice.ReplacePlaceholders("{gueltig}", &q.Invoice)))
}

func (s *Server) quoteIssue(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.issueAndRedirect(w, r, rs, id)
}

func (s *Server) quoteShow(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	q, err := s.st.Quote(id)
	if err != nil {
		return err
	}
	if q.FinalizedAt == "" {
		return s.renderQuoteForm(w, rs, q, "")
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	subject, body := quoteMailTexts(q, settings)
	logs, err := s.st.QuoteEmailLogs(q.ID)
	if err != nil {
		return err
	}
	return s.render(w, rs, "quote_show", Page{Title: "Angebot " + q.Number, Nav: "quotes", Data: map[string]any{
		"Q": q, "MailOK": s.cfg.Mail.Enabled(), "MailSubject": subject, "MailBody": body, "MailLog": logs,
		"BCC": settings.EmailBCC && settings.Email != "",
	}})
}

func (s *Server) quoteDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteQuoteDraft(id); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, fmt.Sprintf("/quotes/%d", id), ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "angebotsentwurf gelöscht", "quote", id, "")
	return s.redirect(w, r, rs, "/quotes", "Entwurf gelöscht.")
}

func (s *Server) quoteStatus(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/quotes/%d", id)
	status := r.FormValue("status")
	if err := s.st.SetQuoteStatus(id, status); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "angebotsstatus", "quote", id, status)
	return s.redirect(w, r, rs, back, "Angebot ist jetzt „"+store.QuoteStatusLabel(status)+"“.")
}

func (s *Server) quoteInvoice(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.QuoteToInvoice(id)
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, fmt.Sprintf("/quotes/%d", id), ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "rechnung aus angebot", "quote", id, fmt.Sprintf("Rechnungsentwurf #%d", inv.ID))
	msg := "Rechnungsentwurf aus dem Angebot angelegt. Bitte Leistungsdatum und Positionen prüfen und dann festschreiben."
	if inv.IsFinal() {
		msg = fmt.Sprintf("Schlussrechnung als Entwurf angelegt, %d Abschlagsrechnung(en) abgezogen. Bitte Leistungsdatum und Positionen prüfen und dann festschreiben.", len(inv.DepositIDs))
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", inv.ID), msg)
}

// quoteDeposit legt eine Abschlagsrechnung über einen Prozentsatz des Angebots als Entwurf an.
func (s *Server) quoteDeposit(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/quotes/%d", id)
	pct, err := parsePercent(r.FormValue("percent"))
	if err != nil {
		return s.redirect(w, r, rs, back, "Abschlag: "+err.Error())
	}
	inv, err := s.st.DepositFromQuote(id, pct)
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, back, ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "abschlagsrechnung aus angebot", "quote", id, fmt.Sprintf("Rechnungsentwurf #%d (%s)", inv.ID, money.Rate(pct)))
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", inv.ID),
		"Abschlagsrechnung als Entwurf angelegt. Bitte prüfen und festschreiben.")
}

func (s *Server) quotePDF(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	q, err := s.st.Quote(id)
	if err != nil {
		return err
	}
	var pdf []byte
	name := fmt.Sprintf("Angebotsentwurf-%d.pdf", id)
	if q.FinalizedAt == "" {
		settings, err := s.st.DocumentSettings()
		if err != nil {
			return err
		}
		if pdf, err = invoice.RenderPDF(&q.Invoice, settings, true); err != nil {
			return err
		}
	} else {
		if pdf, err = s.st.QuotePDF(id); err != nil {
			return err
		}
		name = q.Number + ".pdf"
	}
	w.Header().Set("Content-Type", "application/pdf")
	disp := "inline"
	if r.URL.Query().Get("download") == "1" {
		disp = "attachment"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, safeFilename(name)))
	_, err = w.Write(pdf)
	return err
}

// quoteMailTexts füllt Betreff und Text der Angebots-E-Mail.
func quoteMailTexts(q *store.Quote, st store.Settings) (subject, body string) {
	r := strings.NewReplacer("{firma}", st.CompanyName, "{kunde}", q.CustName, "{ansprechpartner}", q.CustContact)
	return r.Replace(invoice.ReplacePlaceholders(st.QuoteEmailSubject, &q.Invoice)), r.Replace(invoice.ReplacePlaceholders(st.QuoteEmailBody, &q.Invoice))
}

func (s *Server) sendQuote(ctx context.Context, q *store.Quote, env envelope, actor string) error {
	pdf, err := s.st.QuotePDF(q.ID)
	if err != nil {
		return err
	}
	st, err := s.st.Settings()
	if err != nil {
		return err
	}
	atts := []mail.Attachment{{Name: safeFilename(q.Number) + ".pdf", Mime: "application/pdf", Data: pdf}}
	if err := s.deliver(ctx, st, env, atts, store.EmailLog{DocKind: "quote", QuoteID: q.ID, Actor: actor}); err != nil {
		s.st.Audit(actor, "angebot nicht versendet", "quote", q.ID, err.Error())
		return err
	}
	s.st.MarkQuoteSent(q.ID)
	s.st.Audit(actor, "angebot versendet", "quote", q.ID, env.recipientsText())
	return nil
}

func (s *Server) quoteSend(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	q, err := s.st.Quote(id)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/quotes/%d", id)
	if q.FinalizedAt == "" {
		return s.redirect(w, r, rs, back, "Nicht versendet: Das Angebot ist noch nicht ausgestellt.")
	}
	env, msg := parseEnvelope(r)
	if msg != "" {
		return s.redirect(w, r, rs, back, "Nicht versendet: "+msg)
	}
	if err := s.sendQuote(r.Context(), q, env, rs.user.Username); err != nil {
		return s.redirect(w, r, rs, back, "Versand fehlgeschlagen: "+err.Error())
	}
	return s.redirect(w, r, rs, back, "Angebot an "+env.recipientsText()+" versendet.")
}

// csvSafe verhindert, dass Tabellenprogramme einen Text als Formel ausführen (CSV-Injection):
// Zellen, die mit =, +, -, @, Tab oder Wagenrücklauf beginnen, erhalten ein vorangestelltes Hochkomma.
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// quoteCopy legt aus einem Angebot einen neuen Entwurf an (z. B. für eine geänderte Fassung).
func (s *Server) quoteCopy(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	orig, err := s.st.Quote(id)
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	cp := newQuote(settings)
	cp.Subject, cp.Intro, cp.Closing, cp.Category = orig.Subject, orig.Intro, orig.Closing, orig.Category
	cp.ServiceFrom, cp.ServiceTo = orig.ServiceFrom, orig.ServiceTo
	cp.PricesGross = orig.PricesGross && !settings.SmallBusiness
	cp.DiscountBP = orig.DiscountBP
	if orig.CustomerID > 0 {
		if c, err := s.st.Customer(orig.CustomerID); err == nil {
			cp.ApplyCustomer(c)
		}
	} else {
		cp.CustName, cp.CustContact, cp.CustStreet, cp.CustZip, cp.CustCity, cp.CustCountry =
			orig.CustName, orig.CustContact, orig.CustStreet, orig.CustZip, orig.CustCity, orig.CustCountry
	}
	for _, it := range orig.Items {
		it.ID = 0
		cp.Items = append(cp.Items, it)
	}
	if err := s.st.SaveQuoteDraft(cp); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, fmt.Sprintf("/quotes/%d", id), ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "angebot kopiert", "quote", cp.ID, orig.Number)
	return s.redirect(w, r, rs, fmt.Sprintf("/quotes/%d", cp.ID), "Kopie als neuer Entwurf angelegt.")
}
