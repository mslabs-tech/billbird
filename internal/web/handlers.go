package web

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"billbird/internal/invoice"
	"billbird/internal/money"
	"billbird/internal/store"
)

// ---------- Übersicht ----------

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	year := time.Now().In(store.Loc).Format("2006")
	stats, err := s.st.Stats()
	if err != nil {
		return err
	}
	recent, err := s.st.Invoices(store.InvoiceFilter{Limit: 10})
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	data := map[string]any{"Stats": stats, "Recent": recent, "Year": year, "SmallBusiness": settings.SmallBusiness}
	now := time.Now().In(store.Loc)
	// Einnahmen des Jahres bis heute wie in den Auswertungen bzw. der EÜR: nach Zahlungsdatum, aus Rechnungen und
	// Einnahme-Belegen (Regelbesteuerung netto, Kleinunternehmer brutto)
	_, _, yFrom, yTo := period(url.Values{}, now)
	flows, err := s.st.Flows(yFrom.Format("2006-01-02"), yTo.Format("2006-01-02"))
	if err != nil {
		return err
	}
	var income, fromInvoices int64
	for _, f := range flows {
		if f.Kind != "income" {
			continue
		}
		income += f.Cents
		if f.Source == "invoice" {
			fromInvoices += f.Cents
		}
	}
	data["YearIncome"], data["YearIncomeInvoices"] = income, fromInvoices
	// Verlauf der letzten zwölf Monate (wie in den Auswertungen)
	_, _, from, to := period(url.Values{"z": {"12m"}}, now)
	if rep, err := s.st.BuildReport(from, to); err == nil {
		labels, long := make([]string, len(rep.Buckets)), make([]string, len(rep.Buckets))
		inc, out := make([]int64, len(rep.Buckets)), make([]int64, len(rep.Buckets))
		for i, b := range rep.Buckets {
			labels[i], long[i], inc[i], out[i] = b.Label, b.LongLabel, b.Income, b.Expense
		}
		data["Trend"] = columnChart("Einnahmen und Ausgaben der letzten 12 Monate", labels, long,
			[]series{{"Einnahmen", "s-inc", inc}, {"Ausgaben", "s-exp", out}},
			func(i int) []tipRow { return []tipRow{{"s-profit", "Gewinn", money.EUR(rep.Buckets[i].Profit)}} })
		data["TrendProfit"] = rep.Profit
	}
	notices := s.notices(now)
	data["Notices"] = notices
	return s.render(w, rs, "dashboard", Page{Title: "Übersicht", Nav: "dashboard", Data: data, Urgent: urgentNotices(notices), haveUrgent: true})
}

// ---------- Kunden ----------

func (s *Server) customerList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := r.URL.Query().Get("q")
	all := r.URL.Query().Get("archiv") == "1"
	list, err := s.st.Customers(all, q)
	if err != nil {
		return err
	}
	return s.render(w, rs, "customers", Page{Title: "Kunden", Nav: "customers", Data: map[string]any{"List": list, "Q": q, "All": all}})
}

func (s *Server) customerForm(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	c := &store.Customer{Country: "DE"}
	var invoices []store.Invoice
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if c, err = s.st.Customer(id); err != nil {
			return err
		}
		if invoices, err = s.st.Invoices(store.InvoiceFilter{CustomerID: id, Limit: 50}); err != nil {
			return err
		}
	}
	title := "Neuer Kunde"
	if c.ID > 0 {
		title = c.Name
	}
	return s.renderCustomer(w, rs, title, c, invoices, nil, "")
}

func (s *Server) renderCustomer(w http.ResponseWriter, rs *reqState, title string, c *store.Customer, invoices []store.Invoice, posted map[int64]string, errMsg string) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	fields, err := s.contactFields("customer", c.ID, posted)
	if err != nil {
		return err
	}
	persons, err := s.st.Persons("customer", c.ID)
	if err != nil {
		return err
	}
	return s.render(w, rs, "customer", Page{Title: title, Nav: "customers", Error: errMsg, Data: map[string]any{
		"C": c, "Invoices": invoices, "S": settings, "T": store.TermsFor(c, settings), "Fields": fields, "Persons": persons}})
}

func termsMap(custs []store.Customer, settings store.Settings) map[int64]store.Terms {
	m := make(map[int64]store.Terms, len(custs))
	for k := range custs {
		m[custs[k].ID] = store.TermsFor(&custs[k], settings)
	}
	return m
}

// customerTermsFromForm liest die Zahlungsbedingungen des Kunden ("" = in Ordnung, sonst Fehlermeldung).
func customerTermsFromForm(r *http.Request, c *store.Customer) string {
	pd := strings.TrimSpace(r.FormValue("payment_days"))
	c.OwnPaymentDays, c.PaymentDays = pd != "", 0
	if pd != "" {
		n, err := strconv.Atoi(pd)
		if err != nil || n < 0 || n > 365 {
			return "Zahlungsziel: 0 bis 365 Tage oder leer für die Vorgabe."
		}
		c.PaymentDays = n
	}
	c.SkontoMode, c.SkontoBP, c.SkontoDays = r.FormValue("skonto_mode"), 0, 0
	if c.SkontoMode == "own" {
		bp, err := parsePercent(r.FormValue("skonto"))
		if err != nil {
			return "Eigenes Skonto: Prozentsatz unter 100 %, höchstens zwei Nachkommastellen."
		}
		c.SkontoBP, c.SkontoDays = bp, int(formInt(r, "skonto_days"))
	}
	return ""
}

func customerFromForm(r *http.Request, c *store.Customer) {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	c.Name, c.Contact, c.Street, c.Zip, c.City = f("name"), f("contact"), f("street"), f("zip"), f("city")
	c.Country = strings.ToUpper(f("country"))
	if c.Country == "" {
		c.Country = "DE"
	}
	c.Email, c.VatID, c.BuyerRef, c.Notes, c.ExternalRef = f("email"), strings.ReplaceAll(f("vat_id"), " ", ""), f("buyer_ref"), f("notes"), f("external_ref")
	c.Archived = r.FormValue("archived") == "1"
}

func (s *Server) customerSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	c := &store.Customer{}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if c, err = s.st.Customer(id); err != nil {
			return err
		}
	}
	customerFromForm(r, c)
	values := fieldValuesFromForm(r)
	if msg := customerTermsFromForm(r, c); msg != "" {
		return s.renderCustomer(w, rs, "Kunde", c, nil, values, msg)
	}
	if err := s.st.CheckFieldValues("customer", values); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.renderCustomer(w, rs, "Kunde", c, nil, values, ve.Msg)
		}
		return err
	}
	var err error
	if c.ID == 0 {
		err = s.st.CreateCustomer(c)
	} else {
		err = s.st.UpdateCustomer(c)
	}
	if err != nil {
		return s.renderCustomer(w, rs, "Kunde", c, nil, values, err.Error())
	}
	if err := s.st.SaveFieldValues("customer", c.ID, values); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "kunde gespeichert", "customer", c.ID, c.Name)
	if back := r.FormValue("back"); back == "invoice" {
		return s.redirect(w, r, rs, fmt.Sprintf("/invoices/new?customer=%d", c.ID), "Kunde angelegt.")
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/customers/%d", c.ID), "Kunde gespeichert.")
}

// ---------- Rechnungen ----------

var invoiceTabs = []struct{ Key, Label string }{
	{"", "Alle"}, {"draft", "Entwürfe"}, {"open", "Offen"}, {"overdue", "Überfällig"}, {"paid", "Bezahlt"}, {"cancelled", "Storniert"},
}

// invoiceListLimit begrenzt die Liste; darüber hinaus hilft der Filter (der CSV-Export ist nicht begrenzt).
const invoiceListLimit = 500

// invoiceFilterFrom liest den Filter der Rechnungsliste aus der Adresse. Ungültige Werte werden
// ignoriert (bad nennt sie), damit eine falsch getippte Adresse nicht zu einer leeren Liste führt.
func invoiceFilterFrom(q url.Values) (f store.InvoiceFilter, bad []string) {
	f.Q = strings.TrimSpace(q.Get("q"))
	if len(f.Q) > 200 {
		f.Q, bad = "", append(bad, "Suchbegriff zu lang")
	}
	switch st := q.Get("status"); st {
	case "", "draft", "open", "overdue", "paid", "cancelled":
		f.Status = st
	default:
		bad = append(bad, "Status")
	}
	if y := q.Get("jahr"); y != "" {
		if _, err := time.Parse("2006", y); err == nil && len(y) == 4 {
			f.Year = y
		} else {
			bad = append(bad, "Jahr")
		}
	}
	for _, d := range []struct {
		key, label string
		dst        *string
	}{{"von", "Datum von", &f.From}, {"bis", "Datum bis", &f.To}} {
		if v := q.Get(d.key); v != "" {
			if _, err := time.Parse("2006-01-02", v); err == nil {
				*d.dst = v
			} else {
				bad = append(bad, d.label)
			}
		}
	}
	if v := q.Get("kunde"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
			f.CustomerID = id
		} else {
			bad = append(bad, "Kunde")
		}
	}
	return f, bad
}

// invoiceQuery baut die Adressparameter eines Filters; status wird getrennt gesetzt (Reiter).
func invoiceQuery(f store.InvoiceFilter, status string) string {
	v := url.Values{}
	set := func(k, val string) {
		if val != "" {
			v.Set(k, val)
		}
	}
	set("status", status)
	set("q", f.Q)
	set("jahr", f.Year)
	set("von", f.From)
	set("bis", f.To)
	if f.CustomerID > 0 {
		v.Set("kunde", strconv.FormatInt(f.CustomerID, 10))
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

func (s *Server) invoiceList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	f, bad := invoiceFilterFrom(r.URL.Query())
	f.Limit = invoiceListLimit + 1
	list, err := s.st.Invoices(f)
	if err != nil {
		return err
	}
	more := len(list) > invoiceListLimit
	if more {
		list = list[:invoiceListLimit]
	}
	// Summen nur über festgeschriebene Rechnungen (Entwürfe sind noch keine Forderung)
	var gross, open int64
	var count, drafts int
	for _, i := range list {
		if i.IsDraft() {
			drafts++
			continue
		}
		count++
		gross += i.GrossCents
		if i.Status == "open" && i.Kind == "invoice" {
			open += i.OpenCents()
		}
	}
	custs, err := s.st.Customers(true, "")
	if err != nil {
		return err
	}
	tabs := make([]map[string]string, len(invoiceTabs))
	for k, t := range invoiceTabs {
		tabs[k] = map[string]string{"Key": t.Key, "Label": t.Label, "Href": "/invoices" + invoiceQuery(f, t.Key)}
	}
	filtered := f.Q != "" || f.Year != "" || f.From != "" || f.To != "" || f.CustomerID > 0
	var errMsg string
	if len(bad) > 0 {
		errMsg = "Nicht berücksichtigt (ungültig): " + strings.Join(bad, ", ") + "."
	}
	return s.render(w, rs, "invoices", Page{Title: "Rechnungen", Nav: "invoices", Error: errMsg, Data: map[string]any{
		"List": list, "Filter": f, "Tabs": tabs, "Sum": gross, "Open": open, "Count": count, "Drafts": drafts,
		"More": more, "Limit": invoiceListLimit, "Filtered": filtered, "Customers": custs, "Years": yearOptions(),
		"Export": "/invoices/export.csv" + invoiceQuery(f, f.Status), "Reset": "/invoices" + invoiceQuery(store.InvoiceFilter{}, f.Status),
	}})
}

func (s *Server) invoiceExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	f, _ := invoiceFilterFrom(r.URL.Query())
	list, err := s.st.Invoices(f)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rechnungen.csv"`)
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Nummer", "Art", "Status", "Datum", "Fällig", "Bezahlt am", "Kundennr.", "Kunde", "Netto", "USt", "Brutto", "Storniert Rechnung"})
	for _, i := range list {
		if i.IsDraft() {
			continue
		}
		kind := store.DocTypeLabel(i.DocType)
		if i.Kind == "cancellation" {
			kind = "Storno"
		}
		cw.Write([]string{i.Number, kind, statusLabel(i.Status), i.IssueDate, i.DueDate, i.PaidAt, csvSafe(i.CustNumber), csvSafe(i.CustName),
			money.Format(i.NetCents, 2), money.Format(i.TaxCents, 2), money.Format(i.GrossCents, 2), i.CancelsNumber})
	}
	cw.Flush()
	return cw.Error()
}

type invoiceForm struct {
	Inv       *store.Invoice
	Customers []store.Customer
	Settings  store.Settings
	Tx        *store.BankTx
	Rows      int
	Terms     map[int64]store.Terms // geltende Zahlungsbedingungen je Kunde (für die Übernahme beim Kundenwechsel)
	Templates []store.DocTemplate   // Textvorlagen für Rechnungen
	Project   int64                 // ausgewähltes Projekt
	Deposits  []store.DepositRef    // abziehbare Abschlagsrechnungen des Kunden (Schlussrechnung)
}

func (s *Server) renderInvoiceForm(w http.ResponseWriter, rs *reqState, inv *store.Invoice, tx *store.BankTx, errMsg string) error {
	custs, err := s.st.Customers(false, "")
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	title := "Neue Rechnung"
	if inv.ID > 0 {
		title = "Rechnungsentwurf"
	}
	terms := termsMap(custs, settings)
	if _, ok := terms[inv.CustomerID]; !ok && inv.CustomerID > 0 { // z. B. inzwischen archiviert
		if c, err := s.st.Customer(inv.CustomerID); err == nil {
			terms[c.ID] = store.TermsFor(c, settings)
		}
	}
	if tx == nil && inv.ID > 0 {
		if txs, _ := s.st.Transactions("", inv.ID, 1); len(txs) > 0 {
			tx = &txs[0]
		}
	}
	tpls, err := s.st.DocTemplates("invoice")
	if err != nil {
		return err
	}
	var deps []store.DepositRef
	if inv.CustomerID > 0 {
		if deps, err = s.st.AvailableDeposits(inv.CustomerID, inv.ID); err != nil {
			return err
		}
	}
	return s.render(w, rs, "invoice_edit", Page{Title: title, Nav: "invoices", Error: errMsg, Data: invoiceForm{
		Inv: inv, Customers: custs, Settings: settings, Tx: tx, Rows: len(inv.Items) + 1, Terms: terms, Templates: tpls,
		Project: s.formProject(rs, "invoice", inv.ID), Deposits: deps,
	}})
}

func (s *Server) newDraft(settings store.Settings) *store.Invoice {
	return &store.Invoice{
		SmallBusiness: settings.SmallBusiness,
		SkontoBP:      settings.SkontoBP,
		SkontoDays:    settings.SkontoDays,
		TaxExemptCode: settings.TaxExemptCode,
		TaxExemptNote: settings.TaxExemptNote,
		Intro:         settings.IntroText,
		Closing:       settings.ClosingText,
		Currency:      "EUR",
	}
}

func (s *Server) invoiceNew(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	inv := s.newDraft(settings)
	takeProject(r, rs, "projekt")
	if id := formInt(r, "customer"); id > 0 {
		if c, err := s.st.Customer(id); err == nil {
			inv.ApplyCustomer(c)
			inv.ApplyTerms(store.TermsFor(c, settings))
			inv.Category = s.st.CustomerCategory(c.ID)
		}
	}
	var tx *store.BankTx
	if id := formInt(r, "tx"); id > 0 {
		if tx, err = s.st.Transaction(id); err != nil {
			return err
		}
		net, _ := money.NetFromGross(tx.AmountCents, settings.DefaultTaxRateBP)
		if settings.SmallBusiness {
			net = tx.AmountCents
		}
		inv.ServiceFrom = tx.BookingDate
		inv.Closing = settings.ClosingPaid
		inv.Items = []store.Item{{Description: tx.Purpose, QtyMilli: 1000, PriceCents: net, RateBP: settings.DefaultTaxRateBP}}
	}
	if err := s.applyDocTemplate(r, "invoice", inv); err != nil {
		return err
	}
	return s.renderInvoiceForm(w, rs, inv, tx, "")
}

// invoiceFromForm liest Kopf und Positionen aus dem Formular.
func (s *Server) invoiceFromForm(r *http.Request, inv *store.Invoice) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	if cid := formInt(r, "customer_id"); cid > 0 {
		c, err := s.st.Customer(cid)
		if err != nil {
			return badRequest("Kunde nicht gefunden")
		}
		inv.ApplyCustomer(c)
	} else {
		inv.CustomerID = 0
	}
	inv.IssueDate, inv.ServiceFrom, inv.ServiceTo, inv.DueDate = formDate(r, "issue_date"), formDate(r, "service_from"), formDate(r, "service_to"), formDate(r, "due_date")
	inv.Subject = strings.TrimSpace(r.FormValue("subject"))
	inv.Category = r.FormValue("category")
	if inv.Category == "" && inv.CustomerID > 0 {
		inv.Category = s.st.CustomerCategory(inv.CustomerID)
	}
	inv.Intro, inv.Closing = r.FormValue("intro"), r.FormValue("closing")
	inv.SmallBusiness = settings.SmallBusiness
	inv.PricesGross = r.FormValue("prices_gross") == "1" && !settings.SmallBusiness

	items, errs := parseItems(r, settings)
	inv.Items = items
	// Belegart; Abzüge nur bei der Schlussrechnung (die Positionen dazu erzeugt der Store)
	inv.DocType, inv.DepositIDs = r.FormValue("doc_type"), nil
	if inv.DocType == "final" {
		for _, v := range r.Form["deposit"] {
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
				inv.DepositIDs = append(inv.DepositIDs, id)
			}
		}
	}
	if inv.DiscountBP, err = parsePercent(r.FormValue("discount")); err != nil {
		errs = append(errs, "Rabatt auf die Gesamtsumme: "+err.Error())
	}
	if inv.SkontoBP, err = parsePercent(r.FormValue("skonto")); err != nil || inv.SkontoBP >= 10000 {
		errs = append(errs, "Skonto muss unter 100 % liegen (höchstens zwei Nachkommastellen)")
	}
	inv.SkontoDays = int(formInt(r, "skonto_days"))
	inv.TaxExemptCode, inv.TaxExemptNote = r.FormValue("tax_exempt_code"), r.FormValue("tax_exempt_note")
	inv.Recalc()
	if len(errs) > 0 {
		return badRequest(strings.Join(errs, "; "))
	}
	return nil
}

func (s *Server) invoiceSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	inv := s.newDraft(settings)
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if inv, err = s.st.Invoice(id); err != nil {
			return err
		}
		if !inv.IsDraft() {
			return badRequest(store.ErrNotDraft.Error())
		}
	}
	takeProject(r, rs, "project")
	var tx *store.BankTx
	if id := formInt(r, "tx"); id > 0 && inv.ID == 0 {
		if tx, err = s.st.Transaction(id); err != nil {
			return err
		}
		inv.Source = "bank"
		inv.PaidAt = tx.BookingDate
	}
	if err := s.invoiceFromForm(r, inv); err != nil {
		var he httpError
		if errors.As(err, &he) {
			return s.renderInvoiceForm(w, rs, inv, tx, he.msg)
		}
		return err
	}
	if inv.ID == 0 {
		err = s.st.CreateDraft(inv)
	} else {
		err = s.st.UpdateDraft(inv)
	}
	if ve := (store.ValidationError{}); errors.As(err, &ve) {
		return s.renderInvoiceForm(w, rs, inv, tx, ve.Msg)
	}
	if err != nil {
		return err
	}
	if tx != nil {
		if err := s.st.LinkTransaction(tx.ID, inv.ID, 0); err != nil {
			return err
		}
	}
	if err := s.saveDocProject(r, "invoice", inv.ID); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "entwurf gespeichert", "invoice", inv.ID, money.EUR(inv.GrossCents))
	if r.FormValue("action") == "finalize" {
		return s.finalizeAndRedirect(w, r, rs, inv.ID)
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", inv.ID), "Entwurf gespeichert.")
}

func (s *Server) invoiceShow(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	if inv.IsDraft() {
		return s.renderInvoiceForm(w, rs, inv, nil, "")
	}
	txs, err := s.st.Transactions("", inv.ID, 20)
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	logs, err := s.st.EmailLogs(inv.ID)
	if err != nil {
		return err
	}
	payments, err := s.st.Payments(inv.ID)
	if err != nil {
		return err
	}
	var deduction *store.Deduction
	if inv.SkontoTakenCents != 0 || inv.WrittenOffCents != 0 {
		if deduction, err = s.st.Deduction(inv.ID); err != nil {
			return err
		}
	}
	lastPayment := ""
	for _, p := range payments {
		if p.PaidOn > lastPayment {
			lastPayment = p.PaidOn
		}
	}
	quote, err := s.st.QuoteOf(inv.ID)
	if err != nil {
		return err
	}
	dunning, err := s.dunningView(inv, settings)
	if err != nil {
		return err
	}
	pending, err := s.st.PendingSendFor(inv.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	subject, body := mailTexts(inv, settings)
	return s.render(w, rs, "invoice_show", Page{Title: invoice.Title(inv) + " " + inv.Number, Nav: "invoices", Data: map[string]any{
		"Inv": inv, "Txs": txs, "Payments": payments, "Deduction": deduction, "LastPayment": lastPayment, "Today": store.Today(), "MailOK": s.cfg.Mail.Enabled(),
		"MailSubject": subject, "MailBody": body, "MailLog": logs, "BCC": settings.EmailBCC && settings.Email != "",
		"Dunning": dunning, "Quote": quote, "Pending": pending,
	}})
}

// invoicePendingDismiss verwirft den Hinweis „nicht automatisch versendet“
// (z. B. weil die Rechnung auf anderem Weg zugestellt wurde).
func (s *Server) invoicePendingDismiss(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.st.PendingSendFor(id)
	if errors.Is(err, store.ErrNotFound) {
		return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), "Kein offener Versandhinweis.")
	}
	if err != nil {
		return err
	}
	if err := s.st.DismissPendingSend(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "versandhinweis erledigt", "invoice", id, p.Problem)
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), "Hinweis als erledigt markiert.")
}

func (s *Server) invoiceDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteDraft(id); err != nil {
		return badRequest(err.Error())
	}
	s.st.Audit(rs.user.Username, "entwurf gelöscht", "invoice", id, "")
	return s.redirect(w, r, rs, "/invoices", "Entwurf gelöscht.")
}

func (s *Server) invoiceFinalize(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.finalizeAndRedirect(w, r, rs, id)
}

func (s *Server) finalizeAndRedirect(w http.ResponseWriter, r *http.Request, rs *reqState, id int64) error {
	inv, err := s.finalize(id, rs.user.Username)
	if err != nil {
		return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), "Festschreiben nicht möglich: "+err.Error())
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), "Rechnung "+inv.Number+" festgeschrieben.")
}

func (s *Server) invoicePaid(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	date := ""
	if r.FormValue("paid") == "1" {
		if date = formDate(r, "paid_at"); date == "" {
			date = store.Today()
		}
	}
	back := fmt.Sprintf("/invoices/%d", id)
	// Betrag angegeben: Teilzahlung (oder Rest) erfassen
	if v := strings.TrimSpace(r.FormValue("amount")); date != "" && v != "" {
		amount, err := money.Parse(v, 2)
		if err != nil {
			return s.redirect(w, r, rs, back, "Betrag ungültig.")
		}
		inv, err := s.st.Invoice(id)
		if err != nil {
			return err
		}
		if inv.Kind == "cancellation" {
			amount = -abs64(amount) // Erstattung
		}
		p, err := s.st.AddPayment(id, date, amount, 0, "manual", strings.TrimSpace(r.FormValue("note")))
		if err != nil {
			if ve := (store.ValidationError{}); errors.As(err, &ve) {
				return s.redirect(w, r, rs, back, ve.Msg)
			}
			return err
		}
		s.st.Audit(rs.user.Username, "zahlung erfasst", "invoice", id, p.String())
		inv, _ = s.st.Invoice(id)
		msg := "Zahlung über " + money.EUR(amount) + " erfasst."
		if inv.Status == "paid" {
			msg += " Die Rechnung ist damit vollständig bezahlt."
		} else {
			msg += " Noch offen: " + money.EUR(inv.OpenCents()) + "."
		}
		return s.redirect(w, r, rs, back, msg)
	}
	if err := s.st.SetPaid(id, date); err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) {
			return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), ve.Msg)
		}
		return badRequest(err.Error())
	}
	s.st.Audit(rs.user.Username, "zahlungsstatus", "invoice", id, date)
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	msg := "Als bezahlt markiert."
	switch {
	case inv.Kind == "cancellation" && date != "":
		msg = "Erstattung erfasst."
	case inv.Kind == "cancellation":
		msg = "Erstattung entfernt, Storno wieder offen."
	case date == "":
		msg = "Zahlung entfernt, Rechnung wieder offen."
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), msg)
}

func (s *Server) invoiceCancel(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	st, err := s.st.Cancel(id, invoice.Render)
	if err != nil {
		return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), "Storno nicht möglich: "+err.Error())
	}
	s.st.Audit(rs.user.Username, "storniert", "invoice", id, "Stornorechnung "+st.Number)
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", st.ID), "Stornorechnung "+st.Number+" erstellt.")
}

func (s *Server) invoiceCopy(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	orig, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	cp := s.newDraft(settings)
	cp.Subject, cp.Intro, cp.Closing, cp.Category = orig.Subject, orig.Intro, orig.Closing, orig.Category
	cp.PricesGross = orig.PricesGross && !settings.SmallBusiness
	cp.DiscountBP = orig.DiscountBP
	if orig.IsDeposit() { // weiterer Abschlag; Abzüge einer Schlussrechnung werden nicht mitkopiert
		cp.DocType, cp.QuoteID = "deposit", orig.QuoteID
	}
	if orig.Kind == "invoice" && orig.HasSkonto() {
		cp.SkontoBP, cp.SkontoDays = orig.SkontoBP, orig.SkontoDays
	}
	if orig.TaxExemptCode != "" {
		cp.TaxExemptCode, cp.TaxExemptNote = orig.TaxExemptCode, orig.TaxExemptNote
	}
	if orig.Kind == "cancellation" {
		cp.Subject, cp.Intro = "", settings.IntroText
	}
	if orig.CustomerID > 0 {
		if c, err := s.st.Customer(orig.CustomerID); err == nil {
			cp.ApplyCustomer(c)
		}
	}
	for _, it := range orig.Items {
		it.ID = 0
		if it.QtyMilli < 0 && orig.Kind == "cancellation" {
			it.QtyMilli = -it.QtyMilli
		}
		cp.Items = append(cp.Items, it)
	}
	if err := s.st.CreateDraft(cp); err != nil {
		return err
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", cp.ID), "Kopie als neuer Entwurf angelegt.")
}

func (s *Server) invoicePDF(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	var pdf []byte
	name := fmt.Sprintf("Entwurf-%d.pdf", id)
	if inv.IsDraft() {
		settings, err := s.st.DocumentSettings()
		if err != nil {
			return err
		}
		if pdf, err = invoice.RenderPDF(inv, settings, true); err != nil {
			return err
		}
	} else {
		if pdf, _, err = s.st.Documents(id); err != nil {
			return err
		}
		name = inv.Number + ".pdf"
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

func (s *Server) invoiceXML(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	_, xml, err := s.st.Documents(id)
	if err != nil {
		return badRequest("E-Rechnung gibt es erst nach dem Festschreiben")
	}
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.xml"`, safeFilename(inv.Number)))
	_, err = w.Write(xml)
	return err
}

func safeFilename(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r == '/' || r < 32 {
			return '_'
		}
		return r
	}, s)
}

// ---------- Regeln ----------

func (s *Server) ruleList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	rules, err := s.st.Rules()
	if err != nil {
		return err
	}
	exp, err := s.st.ExpenseRules()
	if err != nil {
		return err
	}
	return s.render(w, rs, "rules", Page{Title: "Regeln", Nav: "rules", Data: map[string]any{"Rules": rules, "Expense": exp}})
}

func (s *Server) ruleForm(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	rule := &store.Rule{Active: true, RateBP: settings.DefaultTaxRateBP, Description: "{zweck}", GraceDays: 7}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if rule, err = s.st.Rule(id); err != nil {
			return err
		}
	} else if txID := formInt(r, "tx"); txID > 0 {
		tx, err := s.st.Transaction(txID)
		if err != nil {
			return err
		}
		rule.Name = tx.Counterparty
		rule.MatchCounterparty, rule.MatchIBAN = tx.Counterparty, tx.IBAN
		rule.MinCents, rule.MaxCents = tx.AmountCents, tx.AmountCents
	}
	return s.renderRule(w, rs, rule, settings, "")
}

func (s *Server) renderRule(w http.ResponseWriter, rs *reqState, rule *store.Rule, settings store.Settings, errMsg string) error {
	custs, err := s.st.Customers(false, "")
	if err != nil {
		return err
	}
	return s.render(w, rs, "rule", Page{Title: "Regel", Nav: "rules", Error: errMsg, Data: map[string]any{
		"R": rule, "Customers": custs, "Settings": settings, "MailOK": s.cfg.Mail.Enabled(),
	}})
}

func (s *Server) ruleSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	rule := &store.Rule{}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		rule.ID = id
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	rule.Name, rule.MatchCounterparty, rule.MatchPurpose = f("name"), f("match_counterparty"), f("match_purpose")
	rule.MatchIBAN = strings.ToUpper(strings.ReplaceAll(f("match_iban"), " ", ""))
	rule.Description, rule.Unit, rule.Category = f("description"), f("unit"), f("category")
	rule.CustomerID = formInt(r, "customer_id")
	rule.Active, rule.AutoFinalize = r.FormValue("active") == "1", r.FormValue("auto_finalize") == "1"
	rule.AutoSend, rule.ServicePeriod = r.FormValue("auto_send") == "1", r.FormValue("service_period")
	rule.ExpectMonths, rule.GraceDays = int(formInt(r, "expect_months")), int(formInt(r, "grace_days"))
	var e1, e2, e3 error
	rule.MinCents, e1 = formMoney(r, "min")
	rule.MaxCents, e2 = formMoney(r, "max")
	rule.RateBP = settings.DefaultTaxRateBP
	if v := f("rate"); v != "" {
		rule.RateBP, e3 = money.Parse(v, 2)
	}
	if err := errors.Join(e1, e2, e3); err != nil {
		return s.renderRule(w, rs, rule, settings, err.Error())
	}
	if err := s.st.SaveRule(rule); err != nil {
		return s.renderRule(w, rs, rule, settings, err.Error())
	}
	s.st.Audit(rs.user.Username, "regel gespeichert", "rule", rule.ID, rule.Name)
	res, err := s.processTransactions(r.Context(), rs.user.Username)
	if err != nil {
		return err
	}
	return s.redirect(w, r, rs, "/rules", "Regel gespeichert. "+res.String())
}

func (s *Server) ruleDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteRule(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "regel gelöscht", "rule", id, "")
	return s.redirect(w, r, rs, "/rules", "Regel gelöscht.")
}

// ---------- Einstellungen & Protokoll ----------

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	st, err := s.st.Settings()
	if err != nil {
		return err
	}
	return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st)})
}

func (s *Server) settingsView(st store.Settings) map[string]any {
	design, _ := s.st.DesignInfo()
	tl, _ := s.st.SmallBusinessTimeline()
	return map[string]any{"S": st, "MailOK": s.cfg.Mail.Enabled(), "MailFrom": s.cfg.Mail.From, "Design": design,
		"SBPeriods": tl.Periods(), "SBChanges": tl.Changes}
}

func (s *Server) settingsSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	st, err := s.st.Settings()
	if err != nil {
		return err
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	st.CompanyName, st.Owner, st.Street, st.Zip, st.City = f("company_name"), f("owner"), f("street"), f("zip"), f("city")
	st.Country = strings.ToUpper(f("country"))
	st.Email, st.Phone, st.Website = f("email"), f("phone"), f("website")
	st.TaxNumber, st.VatID, st.Register = f("tax_number"), strings.ReplaceAll(f("vat_id"), " ", ""), f("register")
	st.BankName, st.IBAN, st.BIC = f("bank_name"), strings.ToUpper(strings.ReplaceAll(f("iban"), " ", "")), strings.ToUpper(f("bic"))
	st.PaymentURL = f("payment_url")
	if msg := paymentURLError(st.PaymentURL); msg != "" {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: msg})
	}
	if r.Form.Has("layout") { // Inhaltsblöcke nur, wenn der Reiter „Gestaltung“ mitgeschickt wurde
		on := func(k string) bool { return r.FormValue(k) == "1" }
		st.HideHeader, st.HideSenderLine, st.HideFooter = !on("show_header"), !on("show_sender_line"), !on("show_footer")
		st.HideFooterBank, st.HideGiroCode = !on("show_footer_bank"), !on("show_girocode")
		if msg := st.LayoutError(); msg != "" {
			return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: msg})
		}
		switch st.Font = r.FormValue("font"); st.Font {
		case "", "mono":
		case "custom":
			if d, err := s.st.DesignInfo(); err != nil {
				return err
			} else if d.FontRegular == nil {
				return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
					Error: "Schrift: Bitte zuerst eine eigene Schrift (normal) hochladen."})
			}
		default:
			return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: "Schrift: unbekannte Auswahl."})
		}
	}
	// Kleinunternehmer-Status: Ein Wechsel wird mit Datum eingetragen (smallbusiness.go), erst nach allen Prüfungen
	small, smallFrom := r.FormValue("small_business") == "1", f("small_business_from")
	if smallFrom != "" && !validDate(smallFrom) {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
			Error: "Kleinunternehmer: Das Datum „gilt ab“ ist ungültig."})
	}
	st.SmallBusiness = small // gilt so nur ohne eingetragene Wechsel (Ersteinrichtung), sonst setzt SaveSettings ihn aus ihnen
	st.InvoicePrefix, st.CustomerPrefix = f("invoice_prefix"), f("customer_prefix")
	if r.Form.Has("supplier_prefix") {
		st.SupplierPrefix = f("supplier_prefix")
	}
	st.NumberDigits = int(formInt(r, "number_digits"))
	st.PaymentDays = int(formInt(r, "payment_days"))
	skonto, skErr := parsePercent(r.FormValue("skonto"))
	st.SkontoBP, st.SkontoDays = skonto, int(formInt(r, "skonto_days"))
	st.TaxExemptCode, st.TaxExemptNote = r.FormValue("tax_exempt_code"), f("tax_exempt_note")
	if msg := exemptSettingsError(&st); msg != "" {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: msg})
	}
	if msg := skontoSettingsError(skErr, st); msg != "" {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: msg})
	}
	st.IntroText, st.ClosingText, st.ClosingPaid = r.FormValue("intro_text"), r.FormValue("closing_text"), r.FormValue("closing_paid")
	st.EmailSubject, st.EmailBody = f("email_subject"), r.FormValue("email_body")
	st.EmailBCC = r.FormValue("email_bcc") == "1"
	st.NoAutoLearn = r.FormValue("auto_learn") != "1"
	st.QuotePrefix, st.QuoteDays = f("quote_prefix"), int(formInt(r, "quote_days"))
	st.QuoteIntro, st.QuoteClosing = r.FormValue("quote_intro"), r.FormValue("quote_closing")
	st.QuoteEmailSubject, st.QuoteEmailBody = f("quote_email_subject"), r.FormValue("quote_email_body")
	if st.QuoteDays < 0 || st.QuoteDays > 365 { // leer bzw. 0 = Standard (30 Tage)
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
			Error: "Angebote: Gültigkeit 1 bis 365 Tage."})
	}
	if st.QuotePrefix == "" {
		st.QuotePrefix = store.DefaultSettings().QuotePrefix
	}
	if st.QuotePrefix == st.InvoicePrefix {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
			Error: "Angebote brauchen ein anderes Präfix als Rechnungen, damit die Nummern nicht verwechselt werden."})
	}
	st.DunningDays = int(formInt(r, "dunning_days"))
	st.DunningWaitDays = int(formInt(r, "dunning_wait_days"))
	if st.DunningWaitDays < 0 || st.DunningWaitDays > 60 {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
			Error: "Die Wartezeit für Mahnvorschläge muss zwischen 0 und 60 Tagen liegen."})
	}
	for k := range st.DunningFees {
		st.DunningTexts[k] = r.FormValue(fmt.Sprintf("dunning_text_%d", k)) // leer = Mustertext
		v := f(fmt.Sprintf("dunning_fee_%d", k))
		if v == "" {
			st.DunningFees[k] = 0
			continue
		}
		fee, err := money.Parse(v, 2)
		if err != nil || fee < 0 || fee > 100000 {
			return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
				Error: fmt.Sprintf("Mahngebühr „%s“ ist ungültig (0 bis 1.000,00 €).", store.DunningLevelName(k))})
		}
		st.DunningFees[k] = fee
	}
	st.DunningSubject, st.DunningBody = f("dunning_subject"), r.FormValue("dunning_body")
	if st.DunningDays < 0 || st.DunningDays > 90 { // leer bzw. 0 = Standard (7 Tage)
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
			Error: "Die Zahlungsfrist in Mahnungen muss zwischen 1 und 90 Tagen liegen."})
	}
	if v := f("default_tax_rate"); v != "" {
		if st.DefaultTaxRateBP, err = money.Parse(v, 2); err != nil {
			return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: "Steuersatz ungültig"})
		}
	}
	if st.IBAN != "" && !store.ValidIBAN(st.IBAN) {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: "IBAN ist ungültig (Prüfziffer)."})
	}
	if !strings.Contains(st.InvoicePrefix, "{JJJJ}") && !strings.Contains(st.InvoicePrefix, "{YYYY}") {
		return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st),
			Error: "Das Rechnungsnummer-Präfix muss {JJJJ} enthalten, damit die Nummern je Jahr eindeutig bleiben."})
	}
	changed, err := s.st.SetSmallBusiness(small, smallFrom)
	if err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.render(w, rs, "settings", Page{Title: "Einstellungen", Nav: "settings", Data: s.settingsView(st), Error: "Kleinunternehmer: " + ve.Msg})
		}
		return err
	}
	if err := s.st.SaveSettings(st); err != nil {
		return err
	}
	msg := "Einstellungen gespeichert."
	if changed {
		from := smallFrom
		if from == "" {
			from = store.Today()
		}
		what := map[bool]string{true: "Kleinunternehmer", false: "Regelbesteuerung (mit Umsatzsteuer)"}[small]
		s.st.Audit(rs.user.Username, "kleinunternehmer-status gewechselt", "settings", 0, what+" ab "+from)
		msg += " Ab " + germanDay(from) + " gilt: " + what + "."
	}
	s.st.Audit(rs.user.Username, "einstellungen gespeichert", "", 0, "")
	return s.redirect(w, r, rs, "/settings", msg)
}

// smallBusinessDelete löscht den jüngsten Wechsel des Kleinunternehmer-Status.
func (s *Server) smallBusinessDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	c, err := s.st.DeleteLastSmallBusinessChange()
	if err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			return s.redirect(w, r, rs, "/settings#steuer", ve.Msg)
		}
		return err
	}
	s.st.Audit(rs.user.Username, "kleinunternehmer-wechsel gelöscht", "settings", 0, "ab "+c.From)
	return s.redirect(w, r, rs, "/settings#steuer", "Wechsel ab "+germanDay(c.From)+" gelöscht.")
}

func (s *Server) auditPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	log, err := s.st.AuditLog(500)
	if err != nil {
		return err
	}
	return s.render(w, rs, "audit", Page{Title: "Protokoll", Nav: "audit", Data: log})
}

// invoiceCategory ordnet eine Rechnung einer anderen Erlöskategorie zu (auch nach
// dem Festschreiben: die Kategorie ist keine Angabe auf der Rechnung).
func (s *Server) invoiceCategory(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	if err := s.st.SetInvoiceCategory(id, r.FormValue("category")); err != nil {
		return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), err.Error())
	}
	s.st.Audit(rs.user.Username, "kategorie geändert", "invoice", id, inv.Number+" → "+s.st.CategoryLabel(r.FormValue("category")))
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), "Kategorie geändert.")
}

// invoiceEURYear ordnet eine bezahlte Rechnung nach der 10-Tage-Regel (§ 11 EStG)
// einem EÜR-Jahr zu. Ändert weder Beleg noch PDF/XML.
func (s *Server) invoiceEURYear(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	year := strings.TrimSpace(r.FormValue("eur_year"))
	if err := s.st.SetInvoiceEURYear(id, year); err != nil {
		return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), err.Error())
	}
	if year == "" {
		year = inv.PaidAt[:4]
	}
	s.st.Audit(rs.user.Username, "eür-jahr geändert", "invoice", id, inv.Number+" → "+year)
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", id), "EÜR-Jahr geändert.")
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// paymentDelete nimmt eine einzelne Zahlung zurück.
func (s *Server) paymentDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	invID, err := s.st.DeletePayment(id)
	if err != nil {
		if ve := (store.ValidationError{}); errors.As(err, &ve) && invID > 0 {
			return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", invID), ve.Msg)
		}
		if errors.Is(err, store.ErrNotFound) {
			return notFound()
		}
		return badRequest(err.Error())
	}
	s.st.Audit(rs.user.Username, "zahlung zurückgenommen", "invoice", invID, fmt.Sprintf("Zahlung %d", id))
	return s.redirect(w, r, rs, fmt.Sprintf("/invoices/%d", invID), "Zahlung zurückgenommen.")
}

// exemptSettingsError prüft die Vorgabe für den Hinweis auf eine Steuerbefreiung ("" = in Ordnung).
func exemptSettingsError(st *store.Settings) string {
	probe := store.Invoice{TaxExemptCode: st.TaxExemptCode, TaxExemptNote: st.TaxExemptNote}
	if err := probe.NormalizeExemption(); err != nil {
		return "Steuerbefreiung: " + err.Error() + "."
	}
	st.TaxExemptNote = probe.TaxExemptNote
	return ""
}

// skontoSettingsError prüft das Standard-Skonto der Einstellungen ("" = in Ordnung).
func skontoSettingsError(parseErr error, st store.Settings) string {
	switch {
	case parseErr != nil || st.SkontoBP >= 10000:
		return "Skonto: Prozentsatz unter 100 %, höchstens zwei Nachkommastellen."
	case st.SkontoDays < 0 || st.SkontoDays > 365:
		return "Skonto: Frist 1 bis 365 Tage."
	case (st.SkontoBP > 0) != (st.SkontoDays > 0):
		return "Skonto: bitte Prozentsatz und Frist angeben (oder beides leer lassen)."
	case st.SkontoDays > 0 && st.PaymentDays > 0 && st.SkontoDays > st.PaymentDays:
		return "Skonto: Die Skontofrist darf nicht länger sein als das Zahlungsziel."
	}
	return ""
}
