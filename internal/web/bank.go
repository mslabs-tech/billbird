package web

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"billbird/internal/auth"
	"billbird/internal/bank"
	"billbird/internal/money"
	"billbird/internal/psd2"
	"billbird/internal/store"
)

var bankTabs = []struct{ Key, Label string }{
	{"new", "Offen"}, {"matched", "Zugeordnet"}, {"ignored", "Ignoriert"}, {"all", "Alle"},
}

// bankFilter ist der Filter der Bankliste aus der Adresse (Reiter, Richtung, Suche, Jahr, Zeitraum).
type bankFilter struct {
	Status string // new | matched | ignored | all
	Dir    string // "" | in | out
	F      store.TxFilter
}

// bankFilterFrom liest und prüft die Filter; ungültige Angaben werden ignoriert und benannt.
func bankFilterFrom(q url.Values) (bankFilter, []string) {
	var b bankFilter
	var bad []string
	b.Status = "new"
	for _, t := range bankTabs {
		if q.Get("status") == t.Key {
			b.Status = t.Key
		}
	}
	if d := q.Get("dir"); d == "in" || d == "out" {
		b.Dir = d
	}
	b.F.Status, b.F.Direction = b.Status, b.Dir
	if b.Status == "all" {
		b.F.Status = ""
	}
	b.F.Q = strings.TrimSpace(q.Get("q"))
	if len(b.F.Q) > 200 {
		b.F.Q = b.F.Q[:200]
	}
	if v := q.Get("jahr"); v != "" {
		if _, err := time.Parse("2006", v); err == nil && len(v) == 4 {
			b.F.Year = v
		} else {
			bad = append(bad, "Jahr")
		}
	}
	for _, d := range []struct {
		key, label string
		dst        *string
	}{{"von", "Datum von", &b.F.From}, {"bis", "Datum bis", &b.F.To}} {
		if v := q.Get(d.key); v != "" {
			if _, err := time.Parse("2006-01-02", v); err == nil {
				*d.dst = v
			} else {
				bad = append(bad, d.label)
			}
		}
	}
	return b, bad
}

// values liefert die Adressparameter; status/dir lassen sich für Reiter überschreiben.
func (b bankFilter) values(status, dir string) url.Values {
	v := url.Values{}
	set := func(k, val string) {
		if val != "" {
			v.Set(k, val)
		}
	}
	set("status", status)
	set("dir", dir)
	set("q", b.F.Q)
	set("jahr", b.F.Year)
	set("von", b.F.From)
	set("bis", b.F.To)
	return v
}

func (b bankFilter) href(path, status, dir string) string {
	if v := b.values(status, dir); len(v) > 0 {
		return path + "?" + v.Encode()
	}
	return path
}

// Filtered: Suche, Jahr oder Zeitraum gesetzt.
func (b bankFilter) Filtered() bool {
	return b.F.Q != "" || b.F.Year != "" || b.F.From != "" || b.F.To != ""
}

// bankBack ist die Rückkehradresse nach einer Aktion in der Liste: der Filter aus dem
// Feld ret, neu aufgebaut (keine beliebigen Weiterleitungen).
func bankBack(r *http.Request) string {
	q, _ := url.ParseQuery(r.FormValue("ret"))
	b, _ := bankFilterFrom(q)
	return b.href("/bank", b.Status, b.Dir)
}

// bankListLimit begrenzt die angezeigten Buchungen; Summen und CSV-Export umfassen alle Treffer.
const bankListLimit = 1000

func (s *Server) bankList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	b, bad := bankFilterFrom(r.URL.Query())
	f := b.F
	f.Limit = bankListLimit
	txs, err := s.st.FindTransactions(f)
	if err != nil {
		return err
	}
	totals, err := s.st.TxTotals(b.F)
	if err != nil {
		return err
	}
	open, err := s.st.Invoices(store.InvoiceFilter{Status: "open", Kind: "invoice"})
	if err != nil {
		return err
	}
	refunds, err := s.st.Invoices(store.InvoiceFilter{Status: "open", Kind: "cancellation"})
	if err != nil {
		return err
	}
	unpaid, err := s.st.Receipts(store.ReceiptFilter{Kind: "expense", Status: "unpaid", Limit: -1})
	if err != nil {
		return err
	}
	conns, err := s.st.BankConnections()
	if err != nil {
		return err
	}
	// Vorschläge aus gelernten Zuordnungen für offene Buchungen (Abbuchungen und Eingänge)
	suggest := map[int64]*store.Suggestion{}
	if learner, err := s.st.Learner(); err == nil {
		for i := range txs {
			if txs[i].Status == "new" && txs[i].AmountCents != 0 {
				if sg := learner.Suggest(&txs[i]); sg.Action != "" {
					suggest[txs[i].ID] = &sg
				}
			}
		}
	}
	tabs := make([]map[string]string, len(bankTabs))
	for k, t := range bankTabs {
		tabs[k] = map[string]string{"Key": t.Key, "Label": t.Label, "Href": b.href("/bank", t.Key, b.Dir)}
	}
	dirs := []map[string]string{
		{"Key": "", "Label": "Alle", "Href": b.href("/bank", b.Status, "")},
		{"Key": "in", "Label": "Eingänge", "Href": b.href("/bank", b.Status, "in")},
		{"Key": "out", "Label": "Abbuchungen", "Href": b.href("/bank", b.Status, "out")},
	}
	// Stripe-Auszahlungen von Hand zuordnen: je offener Bankbuchung die offenen Auszahlungen mit genau dem Betrag
	stripeFor := map[int64][]store.StripeTx{}
	if s.cfg.Stripe != nil {
		payouts, err := s.st.OpenStripePayouts()
		if err != nil {
			return err
		}
		for _, tx := range txs {
			if tx.Status != "new" {
				continue
			}
			for _, p := range payouts {
				if p.Type == "payout" && tx.AmountCents == -p.AmountCents {
					stripeFor[tx.ID] = append(stripeFor[tx.ID], p)
				}
			}
		}
	}
	var errMsg string
	if len(bad) > 0 {
		errMsg = "Nicht berücksichtigt (ungültig): " + strings.Join(bad, ", ") + "."
	}
	return s.render(w, rs, "bank", Page{Title: "Bankumsätze", Nav: "bank", Error: errMsg, Data: map[string]any{
		"Txs": txs, "Status": b.Status, "Dir": b.Dir, "Tabs": tabs, "Dirs": dirs, "Open": open, "Refunds": refunds, "Unpaid": unpaid,
		"Conns": conns, "BankOK": s.cfg.Bank != nil, "Suggest": suggest, "StripeFor": stripeFor, "Filter": b, "Years": yearOptions(), "Totals": totals,
		"More": totals.Count > len(txs), "Limit": bankListLimit, "Ret": b.values(b.Status, b.Dir).Encode(),
		"Export": b.href("/bank/export.csv", b.Status, b.Dir), "Reset": b.href("/bank", b.Status, b.Dir),
	}})
}

// bankExport liefert alle Buchungen zum Filter der Liste als CSV (ohne Grenze).
func (s *Server) bankExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	b, _ := bankFilterFrom(r.URL.Query())
	f := b.F
	f.Limit = -1
	txs, err := s.st.FindTransactions(f)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bankumsaetze.csv"`)
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Buchungstag", "Wertstellung", "Auftraggeber/Empfänger", "IBAN", "Verwendungszweck", "Betrag", "Währung", "Status", "Rechnung", "Beleg", "Notiz"})
	for _, t := range txs {
		cw.Write([]string{t.BookingDate, t.ValueDate, csvSafe(t.Counterparty), csvSafe(t.IBAN), csvSafe(t.Purpose), money.Format(t.AmountCents, 2),
			t.Currency, statusLabel(t.Status), t.InvoiceNo, t.ReceiptNo, csvSafe(t.Note)})
	}
	cw.Flush()
	return cw.Error()
}

func (s *Server) bankImport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return s.redirect(w, r, rs, "/bank", "Bitte eine Datei auswählen.")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 10<<20))
	if err != nil {
		return err
	}
	txs, err := bank.Parse(data)
	if err != nil {
		return s.redirect(w, r, rs, "/bank", "Import fehlgeschlagen: "+err.Error())
	}
	added, dup, err := s.st.ImportTransactions(txs)
	if err != nil {
		return err
	}
	res, err := s.processTransactions(r.Context(), rs.user.Username)
	if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "bankimport", "", 0, fmt.Sprintf("%s: %d neu, %d doppelt", hdr.Filename, added, dup))
	return s.redirect(w, r, rs, "/bank", fmt.Sprintf("%d Buchungen importiert (%d schon vorhanden). %s", added, dup, res))
}

func (s *Server) bankProcess(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	res, err := s.processTransactions(r.Context(), rs.user.Username)
	if err != nil {
		return err
	}
	return s.redirect(w, r, rs, "/bank", res.String())
}

func (s *Server) bankAssign(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	tx, err := s.st.Transaction(id)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(formInt(r, "invoice_id"))
	if err != nil {
		return s.redirect(w, r, rs, bankBack(r), "Bitte eine Rechnung auswählen.")
	}
	// Zahlungseingang gehört zu einer Rechnung, Zahlungsausgang zu einer Erstattung (Storno)
	if (inv.Kind == "cancellation") != (tx.AmountCents < 0) {
		return s.redirect(w, r, rs, bankBack(r), "Eingänge lassen sich nur Rechnungen, Ausgänge nur Erstattungen (Stornorechnungen) zuordnen.")
	}
	msg := fmt.Sprintf("Buchung der Rechnung %s zugeordnet.", inv.Number)
	if inv.Status == "open" {
		// Bis zum offenen Betrag als (Teil-)Zahlung bzw. Erstattung; ein Mehrbetrag wird nicht verbucht.
		open := inv.OpenCents()
		amount := tx.AmountCents
		if abs64(amount) > abs64(open) {
			amount = open
		}
		if _, err := s.st.AddPayment(inv.ID, tx.BookingDate, amount, tx.ID, "bank", ""); err != nil {
			return s.redirect(w, r, rs, bankBack(r), err.Error())
		}
		switch {
		case amount != open:
			msg += fmt.Sprintf(" Teilzahlung über %s erfasst, noch offen: %s.", money.EUR(amount), money.EUR(open-amount))
		case inv.Kind == "cancellation":
			msg += " Erstattung ist jetzt erfasst."
		default:
			msg += " Rechnung ist jetzt bezahlt."
		}
		if amount != tx.AmountCents {
			msg += fmt.Sprintf(" Achtung: Die Buchung ist um %s höher als der offene Betrag – der Mehrbetrag ist nicht verbucht (z. B. Mahngebühr oder Doppelzahlung bitte gesondert erfassen).",
				money.EUR(abs64(tx.AmountCents-amount)))
		}
	}
	if err := s.st.LinkTransaction(tx.ID, inv.ID, 0); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "zahlung zugeordnet", "invoice", inv.ID, fmt.Sprintf("Buchung %d", tx.ID))
	return s.redirect(w, r, rs, bankBack(r), msg)
}

func (s *Server) bankAssignReceipt(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	tx, err := s.st.Transaction(id)
	if err != nil {
		return err
	}
	rc, err := s.st.Receipt(formInt(r, "receipt_id"))
	if err != nil {
		return s.redirect(w, r, rs, bankBack(r), "Bitte einen Beleg auswählen.")
	}
	if err := s.st.LinkTransactionReceipt(tx.ID, rc.ID); err != nil {
		return err
	}
	if rc.PaidAt == "" {
		s.st.SetReceiptPaid(rc.ID, tx.BookingDate, "bank")
	}
	msg := "Buchung dem Beleg " + rc.Number + " zugeordnet."
	if -tx.AmountCents != rc.GrossCents && tx.AmountCents != rc.GrossCents {
		msg += fmt.Sprintf(" Achtung: Betrag weicht ab (%s statt %s).", money.EUR(tx.AmountCents), money.EUR(rc.GrossCents))
	}
	s.st.Audit(rs.user.Username, "zahlung zugeordnet", "receipt", rc.ID, fmt.Sprintf("Buchung %d", tx.ID))
	return s.redirect(w, r, rs, bankBack(r), msg)
}

// bankAssignStripePayout ordnet eine Bankbuchung von Hand einer offenen Stripe-Auszahlung (bzw. einem Einzug)
// zu – für Fälle, in denen die automatische Zuordnung nicht greift. Der Betrag muss genau stimmen (Store prüft).
func (s *Server) bankAssignStripePayout(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if s.cfg.Stripe == nil {
		return badRequest("Stripe ist nicht eingerichtet")
	}
	payout := r.FormValue("payout")
	if payout == "" || len(payout) > 100 {
		return s.redirect(w, r, rs, bankBack(r), "Bitte eine Stripe-Auszahlung auswählen.")
	}
	s.procMu.Lock()
	err = s.st.LinkStripePayout(payout, id)
	s.procMu.Unlock()
	if ve := (store.ValidationError{}); errors.As(err, &ve) {
		return s.redirect(w, r, rs, bankBack(r), ve.Msg)
	} else if err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "stripe-auszahlung von hand zugeordnet", "bank_tx", id, payout)
	return s.redirect(w, r, rs, bankBack(r), "Buchung der Stripe-Auszahlung zugeordnet (Geldtransit).")
}

func (s *Server) bankStatus(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	tx, err := s.st.Transaction(id)
	if err != nil {
		return err
	}
	status := r.FormValue("status")
	if status != "new" && status != "ignored" {
		return badRequest("ungültiger Status")
	}
	// Zuordnung lösen: Zahlungen aus dieser Buchung zurücknehmen, Rechnung bzw. Beleg wieder öffnen.
	if tx.InvoiceID > 0 {
		if err := s.st.DeletePaymentsForTx(tx.ID); err != nil {
			if ve := (store.ValidationError{}); errors.As(err, &ve) {
				return s.redirect(w, r, rs, bankBack(r), ve.Msg)
			}
			return err
		}
	}
	if tx.ReceiptID > 0 {
		if others, _ := s.st.FindTransactions(store.TxFilter{Status: "matched", ReceiptID: tx.ReceiptID}); len(others) <= 1 {
			if rc, err := s.st.Receipt(tx.ReceiptID); err == nil && rc.PaymentMethod == "bank" {
				s.st.SetReceiptPaid(rc.ID, "", "")
			}
		}
	}
	if err := s.st.UnlinkStripePayout(id); err != nil {
		return err
	}
	if err := s.st.SetTransactionStatus(id, status, strings.TrimSpace(r.FormValue("note"))); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "buchung "+statusLabel(status), "bank_tx", id, r.FormValue("note"))
	return s.redirect(w, r, rs, bankBack(r), "Buchung aktualisiert.")
}

// ---------- Automatischer Kontoabruf (Enable Banking) ----------

func (s *Server) aspsps(ctx context.Context) ([]psd2.ASPSP, error) {
	s.aspspMu.Lock()
	defer s.aspspMu.Unlock()
	if s.aspspCache != nil && time.Since(s.aspspTime) < time.Hour {
		return s.aspspCache, nil
	}
	list, err := s.cfg.Bank.ASPSPs(ctx, "DE")
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	s.aspspCache, s.aspspTime = list, time.Now()
	return list, nil
}

func (s *Server) bankConnectPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	data := map[string]any{"BankOK": s.cfg.Bank != nil, "BaseURL": s.cfg.BaseURL}
	if s.cfg.Bank != nil {
		list, err := s.aspsps(r.Context())
		if err != nil {
			data["APIError"] = err.Error()
		}
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		var hits []psd2.ASPSP
		for _, a := range list {
			if q != "" && strings.Contains(strings.ToLower(a.Name), q) {
				hits = append(hits, a)
			}
		}
		data["Q"], data["Hits"], data["Total"] = q, hits, len(list)
	}
	return s.render(w, rs, "bank_connect", Page{Title: "Bankkonto verbinden", Nav: "bank", Data: data})
}

func (s *Server) bankConnectStart(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	if s.cfg.Bank == nil {
		return badRequest("Kontoabruf ist nicht eingerichtet")
	}
	if s.cfg.BaseURL == "" {
		return badRequest("ERP_BASE_URL ist nicht gesetzt")
	}
	list, err := s.aspsps(r.Context())
	if err != nil {
		return err
	}
	name := r.FormValue("aspsp")
	var a *psd2.ASPSP
	for i := range list {
		if list[i].Name == name {
			a = &list[i]
		}
	}
	if a == nil {
		return badRequest("Bank nicht gefunden")
	}
	psu := "business"
	if r.FormValue("psu_type") == "personal" {
		psu = "personal"
	}
	state := auth.RandomToken(24)
	if err := s.st.CreatePendingConnection(a.Name, a.Country, state); err != nil {
		return err
	}
	u, err := s.cfg.Bank.StartAuth(r.Context(), *a, psu, strings.TrimRight(s.cfg.BaseURL, "/")+"/bank/connect/callback", state)
	if err != nil {
		return s.redirect(w, r, rs, "/bank/connect", "Verbindung konnte nicht gestartet werden: "+err.Error())
	}
	s.st.Audit(rs.user.Username, "bankverbindung gestartet", "", 0, a.Name)
	// Kein Redirect: die CSP (form-action 'self') verbietet Weiterleitungen nach Formularen zu fremden Seiten.
	return s.render(w, rs, "bank_redirect", Page{Title: "Weiter zur Bank", Nav: "bank", Data: map[string]any{"URL": u, "Bank": a.Name}})
}

// bankConnectCallback empfängt die Rückleitung von der Bank. Die Sitzungs-Cookies
// fehlen hier (SameSite=Strict bei seitenübergreifender Navigation); abgesichert
// ist der Aufruf über den einmaligen, zufälligen state-Wert.
func (s *Server) bankConnectCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	page := func(ok bool, msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
		}
		s.render(w, nil, "bank_connected", Page{Title: "Bankverbindung", Data: map[string]any{"OK": ok, "Msg": msg}})
	}
	pending, err := s.st.PendingConnectionByState(q.Get("state"))
	if err != nil || q.Get("state") == "" {
		page(false, "Unbekannte oder abgelaufene Anfrage. Bitte die Verbindung erneut starten.")
		return
	}
	pending.Status = "removed"
	if e := q.Get("error"); e != "" {
		s.st.SaveConnection(pending)
		page(false, "Die Bank hat die Freigabe nicht erteilt ("+e+").")
		return
	}
	if s.cfg.Bank == nil {
		page(false, "Kontoabruf ist nicht eingerichtet.")
		return
	}
	sess, err := s.cfg.Bank.CreateSession(r.Context(), q.Get("code"))
	if err != nil {
		s.st.SaveConnection(pending)
		slog.Error("bankverbindung", "err", err)
		page(false, "Die Sitzung konnte nicht angelegt werden: "+err.Error())
		return
	}
	n := 0
	for i, acc := range sess.Accounts {
		c := pending
		if i > 0 {
			c = &store.BankConnection{AspspName: pending.AspspName, AspspCountry: pending.AspspCountry}
		}
		c.SessionID, c.AccountUID, c.IBAN = sess.SessionID, acc.UID, acc.AccountID.IBAN
		c.AccountName = strings.TrimSpace(acc.Name + " " + acc.Product)
		c.Status, c.ValidUntil, c.LastError = "active", normalizeTime(sess.Access.ValidUntil), ""
		if err := s.st.SaveConnection(c); err != nil {
			page(false, "Speichern fehlgeschlagen.")
			return
		}
		s.st.RemoveConnectionsForIBAN(c.IBAN, c.ID)
		n++
	}
	if n == 0 {
		s.st.SaveConnection(pending)
		page(false, "Die Bank hat keine Konten freigegeben.")
		return
	}
	s.st.Audit("bank", "bankverbindung aktiv", "", 0, fmt.Sprintf("%s, %d Konto/Konten", pending.AspspName, n))
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		s.syncAll(ctx, "automatik", true)
	}()
	page(true, fmt.Sprintf("%d Konto/Konten verbunden. Die Umsätze werden jetzt abgerufen.", n))
}

func normalizeTime(v string) string {
	for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07:00", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(l, v); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return v
}

func (s *Server) bankSyncNow(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	if s.cfg.Bank == nil {
		return badRequest("Kontoabruf ist nicht eingerichtet")
	}
	msg := s.syncAll(r.Context(), rs.user.Username, true)
	return s.redirect(w, r, rs, "/bank", msg)
}

func (s *Server) bankConnectionDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	c, err := s.st.BankConnection(id)
	if err != nil {
		return err
	}
	if s.cfg.Bank != nil && c.SessionID != "" {
		if err := s.cfg.Bank.DeleteSession(r.Context(), c.SessionID); err != nil {
			slog.Warn("sitzung löschen", "err", err)
		}
	}
	c.Status = "removed"
	if err := s.st.SaveConnection(c); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "bankverbindung entfernt", "", 0, c.IBAN)
	return s.redirect(w, r, rs, "/bank", "Bankverbindung entfernt.")
}

// syncAll ruft alle aktiven Konten ab. force=false: nur Konten, deren letzter
// Abruf länger als das eingestellte Intervall zurückliegt.
func (s *Server) syncAll(ctx context.Context, actor string, force bool) string {
	conns, err := s.st.BankConnections()
	if err != nil {
		return "Fehler: " + err.Error()
	}
	var parts []string
	total := 0
	for i := range conns {
		c := &conns[i]
		if c.Status != "active" {
			continue
		}
		if !force && c.LastSyncAt != "" {
			if t, err := time.Parse(time.RFC3339, c.LastSyncAt); err == nil && time.Since(t) < s.cfg.BankSyncEvery {
				continue
			}
		}
		n, err := s.syncConnection(ctx, c)
		if err != nil {
			parts = append(parts, c.IBAN+": "+err.Error())
			continue
		}
		total += n
	}
	msg := fmt.Sprintf("%d neue Buchung(en) abgerufen.", total)
	if total > 0 {
		res, err := s.processTransactions(ctx, actor)
		if err == nil {
			msg += " " + res.String()
		}
	}
	if len(parts) > 0 {
		msg += " Fehler: " + strings.Join(parts, " · ")
	}
	return msg
}

func (s *Server) syncConnection(ctx context.Context, c *store.BankConnection) (int, error) {
	if c.Expired() {
		c.Status, c.LastError = "expired", "Bankfreigabe abgelaufen – bitte erneut verbinden"
		s.st.SaveConnection(c)
		return 0, errors.New(c.LastError)
	}
	from := time.Now().AddDate(0, 0, -90)
	if c.LastSyncAt != "" {
		if t, err := time.Parse(time.RFC3339, c.LastSyncAt); err == nil {
			from = t.AddDate(0, 0, -10) // Überlappung: spät gebuchte Umsätze erfassen
		}
	} else if latest, _ := s.st.LatestBookingDate(); latest != "" {
		// Erster Abruf nach CSV-Importen: dort ansetzen, wo die Datei endete.
		if t, err := time.Parse("2006-01-02", latest); err == nil && t.After(from) {
			from = t.AddDate(0, 0, -3)
		}
	}
	txs, err := s.cfg.Bank.Transactions(ctx, c.AccountUID, from)
	if err != nil {
		var ae *psd2.APIError
		if errors.As(err, &ae) && ae.SessionInvalid() {
			c.Status = "expired"
		}
		c.LastError = err.Error()
		s.st.SaveConnection(c)
		return 0, err
	}
	added, _, err := s.st.ImportTransactions(txs)
	if err != nil {
		return 0, err
	}
	c.LastSyncAt, c.LastError = time.Now().UTC().Format(time.RFC3339), ""
	s.st.SaveConnection(c)
	return added, nil
}

// StartJobs startet die Hintergrundaufgaben: wiederkehrende Rechnungen und Kontoabruf.
// indexFiles liest den Text noch nicht erfasster Belegdateien für die Volltextsuche.
func (s *Server) indexFiles(ctx context.Context) {
	if n, err := s.st.IndexPendingFiles(ctx); err != nil && ctx.Err() == nil {
		slog.Error("volltext", "err", err)
	} else if n > 0 {
		slog.Info("volltext: belegdateien gelesen", "anzahl", n)
	}
}

func (s *Server) StartJobs(ctx context.Context) {
	go s.indexFiles(ctx)
	if s.cfg.Stripe != nil && s.cfg.StripeWebhook != "" {
		go s.stripeKickLoop(ctx)
	}
	go func() {
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			if msg := s.runRecurring(ctx, "automatik"); !strings.HasPrefix(msg, "0 ") {
				slog.Info("wiederkehrende rechnungen", "ergebnis", msg)
			}
			if s.cfg.Bank != nil {
				if msg := s.syncAll(ctx, "automatik", false); !strings.HasPrefix(msg, "0 ") {
					slog.Info("kontoabruf", "ergebnis", msg)
				}
			}
			if s.cfg.Stripe != nil && s.stripeDue() {
				if msg, err := s.stripeSync(ctx, "automatik"); err != nil {
					slog.Error("stripe-abruf", "err", err)
				} else if !strings.HasPrefix(msg, "0 ") {
					slog.Info("stripe-abruf", "ergebnis", msg)
				}
			}
			s.st.CleanupSessions()
			timer.Reset(10 * time.Minute)
		}
	}()
}

// bankAccept übernimmt den gelernten Vorschlag für eine Buchung (Beleg anlegen
// bzw. mit dem gelernten Grund ignorieren).
func (s *Server) bankAccept(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	s.procMu.Lock()
	defer s.procMu.Unlock()
	tx, err := s.st.Transaction(id)
	if err != nil {
		return err
	}
	back := bankBack(r)
	if tx.Status != "new" {
		return s.redirect(w, r, rs, back, "Die Buchung ist bereits zugeordnet.")
	}
	learner, err := s.st.Learner()
	if err != nil {
		return err
	}
	sg := learner.Suggest(tx)
	switch sg.Action {
	case "receipt":
		settings, err := s.st.Settings()
		if err != nil {
			return err
		}
		rc, err := s.receiptFromSuggestion(tx, sg, settings, rs.user.Username)
		if err != nil {
			return s.redirect(w, r, rs, back, "Vorschlag nicht übernommen: "+err.Error())
		}
		return s.redirect(w, r, rs, back, fmt.Sprintf("Beleg %s (%s) angelegt.", rc.Number, sg.CategoryLabel))
	case "ignore":
		if err := s.st.SetTransactionStatus(id, "ignored", sg.Note); err != nil {
			return err
		}
		s.st.Audit(rs.user.Username, "buchung ignoriert", "", 0, fmt.Sprintf("Buchung %d: %s (gelernt)", id, sg.Note))
		return s.redirect(w, r, rs, back, "Buchung ignoriert.")
	}
	return s.redirect(w, r, rs, back, "Kein Vorschlag für diese Buchung.")
}
