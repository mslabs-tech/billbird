package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"billbird/internal/invoice"
	"billbird/internal/money"
	"billbird/internal/store"
	"billbird/internal/stripe"
)

// Stripe-Anbindung (für jedes Stripe-Konto): Billbird liest die Bewegungen des
// Stripe-Guthabens und
//   - legt zu jeder Zahlung eine bezahlte Rechnung an (Bruttopreis = gezahlter
//     Betrag) oder verknüpft eine schon per API angelegte Rechnung (external_ref
//     = PaymentIntent- oder Charge-ID). Hat Stripe selbst eine Rechnung gestellt
//     (Stripe Billing), entsteht keine zweite Rechnung, sondern ein Einnahme-Beleg;
//   - fasst die Gebühren je Monat zu einem Ausgabe-Beleg zusammen;
//   - storniert bei voller Erstattung und vermerkt das Erstattungsdatum;
//   - ordnet Auszahlungen der Bankbuchung zu (Geldtransit, keine Einnahme).
// Zahlungsdatum ist der Tag der Zahlung bei Stripe (Gutschrift im Stripe-Guthaben).
// Alles Unklare landet auf der Prüfliste statt geraten zu werden.

const stripeSource = "stripe"

type stripeResult struct {
	New, Invoices, Receipts, Refunds, Payouts, Manual int
	send                                              []stripeSend // nach dem Abruf per E-Mail zu versenden
	quietBefore                                       int64        // Zahlungen davor (Unix) werden nachgeholt: nie per E-Mail
}

type stripeSend struct {
	TxID      string
	InvoiceID int64
}

func (r stripeResult) String() string {
	return fmt.Sprintf("%d neue Stripe-Bewegung(en): %d Rechnung(en), %d Einnahme-Beleg(e), %d Erstattung(en), %d Auszahlung(en), %d zu prüfen.",
		r.New, r.Invoices, r.Receipts, r.Refunds, r.Payouts, r.Manual)
}

func stripeDate(unix int64) string { return time.Unix(unix, 0).In(store.Loc).Format("2006-01-02") }

// stripeSync ruft neue Bewegungen ab und verarbeitet sie.
func (s *Server) stripeSync(ctx context.Context, actor string) (string, error) {
	res, err := s.stripeSyncRes(ctx, actor)
	if err != nil {
		return "", err
	}
	return res.String(), nil
}

func (s *Server) stripeSyncRes(ctx context.Context, actor string) (stripeResult, error) {
	var none stripeResult
	if s.cfg.Stripe == nil {
		return none, errors.New("Stripe ist nicht eingerichtet")
	}
	settings, err := s.st.Settings()
	if err != nil {
		return none, err
	}
	state, err := s.st.StripeState()
	if err != nil {
		return none, err
	}
	since, quietBefore := stripeWindow(settings.StripeFrom, state, time.Now())
	txs, err := s.cfg.Stripe.BalanceTransactions(ctx, since)
	if err != nil {
		s.st.SetStripeState(store.StripeState{LastSyncAt: state.LastSyncAt, LastError: err.Error()})
		return none, err
	}
	s.procMu.Lock()
	res, err := s.stripeProcess(txs, settings, actor, quietBefore)
	if err != nil {
		s.procMu.Unlock()
		s.st.SetStripeState(store.StripeState{LastSyncAt: state.LastSyncAt, LastError: err.Error()})
		return none, err
	}
	s.st.SetStripeState(store.StripeState{LastSyncAt: time.Now().UTC().Format(time.RFC3339)})
	if day := since.In(store.Loc).Format("2006-01-02"); state.FetchedFrom == "" || day < state.FetchedFrom {
		s.st.SetStripeFetchedFrom(day)
	}
	s.matchStripePayouts(actor)
	if res.New > 0 {
		s.st.Audit(actor, "stripe-abruf", "", 0, res.String())
	}
	s.procMu.Unlock()
	// Versand erst nach der Verarbeitung (ohne Sperre, SMTP kann dauern)
	for _, snd := range res.send {
		s.stripeMail(ctx, snd, settings, actor)
	}
	return res, nil
}

// stripeWindow bestimmt, ab wann abgerufen wird. Erster Abruf: ab „Übernehmen ab“ (leer: 90 Tage zurück).
// Danach ab 3 Tage vor dem letzten Abruf (Überlappung; Verarbeitetes wird erkannt) – es sei denn, „Übernehmen ab“
// liegt vor dem bisher frühesten abgerufenen Tag (oder der ist unbekannt): dann wird ab „Übernehmen ab“ nachgeholt.
// quietBefore > 0: Zahlungen vor diesem Zeitpunkt sind nachgeholt und werden nicht per E-Mail verschickt.
func stripeWindow(from string, state store.StripeState, now time.Time) (since time.Time, quietBefore int64) {
	since = now.AddDate(0, 0, -90)
	if t, err := time.ParseInLocation("2006-01-02", from, store.Loc); err == nil {
		since = t
	}
	last, err := time.Parse(time.RFC3339, state.LastSyncAt)
	if err != nil {
		return since, 0 // erster Abruf
	}
	incremental := last.AddDate(0, 0, -3)
	fetched, ferr := time.ParseInLocation("2006-01-02", state.FetchedFrom, store.Loc)
	switch {
	case ferr == nil && !since.Before(fetched):
		// nichts nachzuholen
	case ferr == nil:
		return since, fetched.Unix()
	default: // bisheriger Zeitraum unbekannt (ältere Version): einmal vollständig
		return since, incremental.Unix()
	}
	if incremental.After(since) {
		since = incremental
	}
	return since, 0
}

// stripeProcess verarbeitet Bewegungen, die noch nicht verarbeitet wurden.
// Aufrufer hält procMu.
func (s *Server) stripeProcess(txs []stripe.BalanceTx, settings store.Settings, actor string, quietBefore int64) (stripeResult, error) {
	res := stripeResult{quietBefore: quietBefore}
	sort.SliceStable(txs, func(a, b int) bool { return txs[a].Created < txs[b].Created })
	months := map[string]bool{}
	for i := range txs {
		bt := &txs[i]
		if _, err := s.st.StripeTx(bt.ID); err == nil {
			continue // schon verarbeitet
		} else if !errors.Is(err, store.ErrNotFound) {
			return res, err
		}
		res.New++
		rec := &store.StripeTx{ID: bt.ID, Type: bt.Type, Date: stripeDate(bt.Created), AmountCents: bt.Amount, FeeCents: bt.Fee,
			Currency: strings.ToLower(bt.Currency), SourceID: bt.SourceID(), Status: "done"}
		var err error
		switch {
		case rec.Currency != "eur":
			rec.Status, rec.Note = "manual", "Währung "+strings.ToUpper(rec.Currency)+" – bitte von Hand erfassen (Billbird rechnet nur in Euro)"
		case bt.Type == "charge" || bt.Type == "payment":
			err = s.stripeCharge(bt, rec, settings, actor, &res)
		case bt.Type == "refund" || bt.Type == "payment_refund":
			err = s.stripeRefund(bt, rec, settings, actor, &res)
		case bt.Type == "payout":
			// Negativer Betrag im Guthaben = Auszahlung aufs Konto; positiver = Stripe zieht ein negatives Guthaben
			// vom Bankkonto ein. Beides ist Geldtransit.
			what := "Auszahlung auf das Bankkonto"
			if bt.Amount > 0 {
				what = "Abbuchung vom Bankkonto (Ausgleich des negativen Stripe-Guthabens)"
			}
			rec.Status, rec.Note = "open", what+" – wartet auf die Bankbuchung"
			if p, ok := bt.Payout(); ok && p.ArrivalDate > 0 {
				rec.Note = what + ", erwartet am " + germanDay(stripeDate(p.ArrivalDate)) + " – wartet auf die Bankbuchung"
			}
			res.Payouts++
		case bt.Type == "stripe_fee" || bt.Type == "tax_fee":
			// Gebühr als eigene Bewegung (z. B. Radar, Billing): Betrag ist negativ
			rec.FeeCents += -bt.Amount
			rec.Note = "Stripe-Gebühr: " + bt.Description
		default:
			rec.Status, rec.Note = "manual", "Bewegungsart „"+bt.Type+"“ wird nicht automatisch verbucht – bitte prüfen"
			if bt.Description != "" {
				rec.Note += " (" + bt.Description + ")"
			}
		}
		if err != nil {
			return res, fmt.Errorf("%s: %w", bt.ID, err)
		}
		if rec.Status == "manual" {
			res.Manual++
		}
		if rec.FeeCents != 0 && rec.Currency == "eur" {
			months[rec.Date[:7]] = true
		}
		if err := s.st.SaveStripeTx(rec); err != nil {
			return res, err
		}
	}
	// Monate in zeitlicher Reihenfolge, damit die Belegnummern aufsteigend zum Datum vergeben werden
	for _, m := range slices.Sorted(maps.Keys(months)) {
		if err := s.stripeFeeReceipt(m, settings, actor); err != nil {
			return res, err
		}
	}
	return res, nil
}

func (s *Server) stripeCharge(bt *stripe.BalanceTx, rec *store.StripeTx, settings store.Settings, actor string, res *stripeResult) error {
	ch, ok := bt.Charge()
	if !ok {
		rec.Status, rec.Note = "manual", "Zahlung ohne Details von Stripe – bitte prüfen"
		return nil
	}
	rec.SourceID = ch.ID
	// 1. schon vorhanden (z. B. vom eigenen Shop über die API angelegt)?
	for _, ref := range []string{ch.PaymentIntent, ch.ID} {
		if ref == "" {
			continue
		}
		inv, err := s.st.InvoiceByExternalRef(ref)
		if errors.Is(err, store.ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		rec.InvoiceID = inv.ID
		switch {
		case inv.IsDraft():
			rec.Status, rec.Note = "manual", "Rechnungsentwurf vorhanden – prüfen und festschreiben"
		case inv.GrossCents != bt.Amount:
			rec.Status, rec.Note = "manual", fmt.Sprintf("Betrag weicht ab: Stripe %s, Rechnung %s", money.EUR(bt.Amount), money.EUR(inv.GrossCents))
		case inv.Status == "open":
			if err := s.st.SetPaid(inv.ID, rec.Date); err != nil {
				return err
			}
			rec.Note = "vorhandene Rechnung als bezahlt markiert"
			s.st.Audit(actor, "zahlung über stripe", "invoice", inv.ID, ch.ID)
		default:
			rec.Note = "vorhandene Rechnung"
		}
		return nil
	}
	name := strings.TrimSpace(ch.BillingDetails.Name)
	email := strings.TrimSpace(ch.BillingDetails.Email)
	if email == "" {
		email = ch.ReceiptEmail
	}
	// 2. Stripe hat selbst eine Rechnung gestellt: keine zweite Rechnung (§ 14c UStG), sondern Einnahme-Beleg
	if ch.Invoice != "" {
		return s.stripeIncomeReceipt(rec, bt.Amount, ch.Invoice, firstNonEmpty(name, email, "Stripe-Kunde"),
			"Zahlung zur Stripe-Rechnung "+ch.Invoice, settings, actor, res)
	}
	// 3. Rechnung anlegen
	desc := firstNonEmpty(strings.TrimSpace(ch.Metadata["invoice_description"]), strings.TrimSpace(ch.Description), strings.TrimSpace(settings.StripeItemText))
	if name == "" {
		who := money.EUR(bt.Amount)
		if email != "" {
			who += ", " + email
		}
		rec.Status, rec.Note = "manual", "Stripe liefert keinen Kundennamen – Rechnung bitte von Hand anlegen ("+who+")"
		return nil
	}
	if desc == "" {
		rec.Status, rec.Note = "manual", "Keine Leistungsbeschreibung – bitte unter Stripe einen Standardtext hinterlegen oder die Rechnung von Hand anlegen"
		return nil
	}
	addr := ch.BillingDetails.Address
	req := apiInvoiceReq{Customer: &apiCustomer{ExternalRef: ch.Customer, Name: name, Email: email,
		Street: strings.TrimSpace(addr.Line1 + " " + addr.Line2), Zip: addr.PostalCode, City: addr.City, Country: addr.Country}}
	c, err := s.apiResolveCustomer(&req, actor)
	if err != nil {
		return err
	}
	inv := s.newDraft(settings)
	inv.PricesGross = !settings.SmallBusiness
	inv.ApplyCustomer(c)
	if addr.Line1 != "" || addr.City != "" { // Anschrift dieser Zahlung gilt
		inv.CustStreet, inv.CustZip, inv.CustCity = req.Customer.Street, addr.PostalCode, addr.City
		if addr.Country != "" {
			inv.CustCountry = strings.ToUpper(addr.Country)
		}
	}
	inv.Source, inv.ExternalRef = stripeSource, firstNonEmpty(ch.PaymentIntent, ch.ID)
	inv.IssueDate, inv.PaidAt, inv.Closing = rec.Date, rec.Date, settings.ClosingPaid
	if inv.Category, err = s.apiCategory(settings.StripeCategory, c.ID); err != nil {
		inv.Category = ""
	}
	inv.Items = []store.Item{{Description: desc, QtyMilli: 1000, PriceCents: bt.Amount, RateBP: settings.DefaultTaxRateBP}}
	if err := s.st.CreateDraft(inv); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			rec.Status, rec.Note = "manual", "Rechnung nicht angelegt: "+ve.Msg
			return nil
		}
		return err
	}
	rec.InvoiceID = inv.ID
	res.Invoices++
	s.st.Audit(actor, "entwurf aus stripe", "invoice", inv.ID, ch.ID)
	switch {
	case inv.GrossCents != bt.Amount:
		rec.Status, rec.Note = "manual", fmt.Sprintf("Rechnungsbetrag %s weicht von der Zahlung %s ab – bitte prüfen", money.EUR(inv.GrossCents), money.EUR(bt.Amount))
	case inv.CustCountry != "" && inv.CustCountry != "DE":
		rec.Status, rec.Note = "manual", "Kunde im Ausland ("+inv.CustCountry+") – Besteuerung prüfen (z. B. Reverse-Charge, OSS), dann festschreiben"
	case settings.StripeDraftOnly:
		rec.Note = "als Entwurf angelegt"
	default:
		if _, err := s.finalize(inv.ID, actor); err != nil {
			rec.Status, rec.Note = "manual", "Entwurf angelegt, Festschreiben nicht möglich: "+err.Error()
			return nil
		}
		rec.Note = "Rechnung angelegt"
		switch {
		case !settings.StripeSendMail:
		case bt.Created < res.quietBefore:
			// nachgeholte, womöglich Monate alte Zahlung: Kunden nicht unerwartet anschreiben
			rec.Note += " (nachgeholt, nicht automatisch per E-Mail verschickt – bei Bedarf von Hand senden)"
		default:
			res.send = append(res.send, stripeSend{TxID: rec.ID, InvoiceID: inv.ID})
		}
	}
	return nil
}

// stripeIncomeReceipt erfasst eine Zahlung (bzw. negativ eine Erstattung) zu einer
// Rechnung, die Stripe ausgestellt hat, als Einnahme-Beleg.
func (s *Server) stripeIncomeReceipt(rec *store.StripeTx, gross int64, externalNo, payer, desc string, settings store.Settings, actor string, res *stripeResult) error {
	if r, err := s.st.ReceiptByExternalNo(stripeSource, rec.ID); err == nil {
		rec.ReceiptID = r.ID
		return nil
	}
	cat := settings.StripeCategory
	if c, ok := s.st.Category(cat); !ok || c.Kind != "income" {
		cat = store.PosRevenue
	}
	tax := int64(0)
	small := s.smallBusinessOn(rec.Date, settings)
	if !small {
		r := settings.DefaultTaxRateBP
		tax = money.RoundDiv(gross*r, 10000+r)
	}
	rc := &store.Receipt{Kind: "income", Date: rec.Date, PaidAt: rec.Date, PaymentMethod: "bank", Source: stripeSource,
		Supplier: payer, ExternalNo: rec.ID, Description: desc + " (" + externalNo + ")", Category: cat,
		GrossCents: gross, TaxCents: tax, NetCents: gross - tax}
	if err := s.st.SaveReceipt(rc); err != nil {
		var ve store.ValidationError
		if errors.As(err, &ve) {
			rec.Status, rec.Note = "manual", "Beleg nicht angelegt: "+ve.Msg
			return nil
		}
		return err
	}
	rec.ReceiptID = rc.ID
	res.Receipts++
	rec.Note = "Rechnung von Stripe ausgestellt – als Einnahme erfasst"
	if !small {
		rec.Status, rec.Note = "manual", rec.Note+"; Umsatzsteuer mit "+money.Rate(settings.DefaultTaxRateBP)+" angenommen – mit der Stripe-Rechnung abgleichen"
	}
	s.st.Audit(actor, "einnahme aus stripe", "receipt", rc.ID, rec.ID)
	return nil
}

func (s *Server) stripeRefund(bt *stripe.BalanceTx, rec *store.StripeTx, settings store.Settings, actor string, res *stripeResult) error {
	rf, ok := bt.Refund()
	if !ok || rf.Charge == "" {
		rec.Status, rec.Note = "manual", "Erstattung ohne Bezug zur Zahlung – bitte prüfen"
		return nil
	}
	rec.SourceID = rf.Charge
	amount := -bt.Amount // erstatteter Betrag, positiv
	orig, err := s.st.StripeTxBySource(rf.Charge, "charge")
	if errors.Is(err, store.ErrNotFound) {
		orig, err = s.st.StripeTxBySource(rf.Charge, "payment")
	}
	if errors.Is(err, store.ErrNotFound) {
		rec.Status, rec.Note = "manual", "Erstattung zu einer Zahlung vor dem Abrufzeitraum – bitte von Hand stornieren"
		return nil
	} else if err != nil {
		return err
	}
	res.Refunds++
	switch {
	case orig.ReceiptID > 0: // Stripe-Rechnung: negative Einnahme
		rc, err := s.st.Receipt(orig.ReceiptID)
		if err != nil {
			return err
		}
		return s.stripeIncomeReceipt(rec, -amount, rf.ID, rc.Supplier, "Erstattung", settings, actor, res)
	case orig.InvoiceID == 0:
		rec.Status, rec.Note = "manual", "Zur Zahlung gibt es keine Rechnung – Erstattung bitte von Hand erfassen"
		return nil
	}
	inv, err := s.st.Invoice(orig.InvoiceID)
	if err != nil {
		return err
	}
	rec.InvoiceID = inv.ID
	if amount != inv.GrossCents {
		rec.Status, rec.Note = "manual", fmt.Sprintf("Teilerstattung %s von %s – bitte Rechnung stornieren und neu stellen bzw. korrigieren", money.EUR(amount), money.EUR(inv.GrossCents))
		return nil
	}
	if inv.IsDraft() || inv.Status == "open" {
		rec.Status, rec.Note = "manual", "Erstattung zu einer nicht festgeschriebenen oder unbezahlten Rechnung – bitte prüfen"
		return nil
	}
	stornoID := inv.CancelledByID
	if inv.Status != "cancelled" {
		sto, err := s.st.Cancel(inv.ID, invoice.Render)
		if err != nil {
			rec.Status, rec.Note = "manual", "Storno nicht möglich: "+err.Error()
			return nil
		}
		stornoID = sto.ID
		s.st.Audit(actor, "storniert (stripe-erstattung)", "invoice", inv.ID, "Stornorechnung "+sto.Number)
	}
	sto, err := s.st.Invoice(stornoID)
	if err != nil {
		return err
	}
	if sto.RefundPending() {
		if err := s.st.SetPaid(sto.ID, rec.Date); err != nil {
			return err
		}
	}
	rec.InvoiceID, rec.Note = sto.ID, "Rechnung "+inv.Number+" storniert, Erstattung am "+germanDay(rec.Date)
	return nil
}

// stripeFeeReceipt legt den Gebührenbeleg eines Monats an bzw. setzt seinen Betrag
// auf die Summe aller Gebühren des Monats.
func (s *Server) stripeFeeReceipt(month string, settings store.Settings, actor string) error {
	fees, last, err := s.st.StripeFeeMonth(month)
	if err != nil {
		return err
	}
	no := "stripe-gebuehren-" + month
	rc, err := s.st.ReceiptByExternalNo(stripeSource, no)
	if errors.Is(err, store.ErrNotFound) {
		if fees == 0 {
			return nil
		}
		rc = &store.Receipt{Kind: "expense", Source: stripeSource, ExternalNo: no, Supplier: "Stripe"}
	} else if err != nil {
		return err
	}
	cat := settings.StripeFeeCategory
	if c, ok := s.st.Category(cat); !ok || c.Kind != "expense" || c.NoInputTax {
		cat = "gebuehren"
	}
	if rc.ID == 0 || rc.Category == "" {
		rc.Category = cat
	}
	rc.Date, rc.PaidAt, rc.PaymentMethod = last, last, "bank"
	rc.Description = "Stripe-Gebühren " + month[5:] + "/" + month[:4] + " (Summe der einzelnen Gebühren, vom Stripe-Guthaben abgezogen)"
	rc.GrossCents, rc.TaxCents, rc.NetCents = fees, 0, fees
	if err := s.st.SaveReceipt(rc); err != nil {
		return err
	}
	s.st.Audit(actor, "stripe-gebühren", "receipt", rc.ID, money.EUR(fees))
	return nil
}

// isStripeTransfer erkennt Bankbuchungen von bzw. an Stripe (Auszahlungen).
func isStripeTransfer(tx *store.BankTx) bool {
	return strings.Contains(strings.ToLower(tx.Counterparty+" "+tx.Purpose), "stripe")
}

// matchStripePayouts ordnet offene Auszahlungen neuen Bankbuchungen zu: gleicher
// Betrag, „Stripe“ in Name oder Zweck, Buchung höchstens 5 Tage vor bzw. 10 Tage
// nach dem Auszahlungstag. Gilt in beide Richtungen: Auszahlung = Eingang auf dem
// Konto, Einzug eines negativen Stripe-Guthabens = Abbuchung. Aufrufer hält procMu.
func (s *Server) matchStripePayouts(actor string) int {
	open, err := s.st.OpenStripePayouts()
	if err != nil || len(open) == 0 {
		return 0
	}
	txs, err := s.st.FindTransactions(store.TxFilter{Status: "new", Limit: 1000})
	if err != nil {
		return 0
	}
	used := map[int64]bool{}
	n := 0
	for _, p := range open {
		pd, err := time.Parse("2006-01-02", p.Date)
		if err != nil {
			continue
		}
		for i := range txs {
			tx := &txs[i]
			if used[tx.ID] || tx.AmountCents != -p.AmountCents || !isStripeTransfer(tx) {
				continue
			}
			bd, err := time.Parse("2006-01-02", tx.BookingDate)
			if err != nil || bd.Before(pd.AddDate(0, 0, -5)) || bd.After(pd.AddDate(0, 0, 10)) {
				continue
			}
			if err := s.st.LinkStripePayout(p.ID, tx.ID); err != nil {
				slog.Error("stripe-auszahlung", "err", err)
				break
			}
			used[tx.ID] = true
			n++
			s.st.Audit(actor, "stripe-auszahlung zugeordnet", "bank_tx", tx.ID, p.ID)
			break
		}
	}
	return n
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// stripeDue: automatischer Abruf fällig?
func (s *Server) stripeDue() bool {
	st, err := s.st.StripeState()
	if err != nil {
		return false
	}
	t, err := time.Parse(time.RFC3339, st.LastSyncAt)
	return err != nil || time.Since(t) >= s.cfg.StripeSyncEvery
}

func (s *Server) stripePage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	state, err := s.st.StripeState()
	if err != nil {
		return err
	}
	manual, err := s.st.StripeTxs("manual", 0)
	if err != nil {
		return err
	}
	open, err := s.st.StripeTxs("open", 0)
	if err != nil {
		return err
	}
	recent, err := s.st.StripeTxs("", 100)
	if err != nil {
		return err
	}
	data := map[string]any{"S": settings, "State": state, "Manual": manual, "Open": open, "Recent": recent,
		"Configured": s.cfg.Stripe != nil, "Every": int(s.cfg.StripeSyncEvery.Hours()),
		"Webhook": s.cfg.StripeWebhook != "", "WebhookURL": strings.TrimRight(s.cfg.BaseURL, "/") + "/stripe/webhook",
		"MailEnabled": s.cfg.Mail.Enabled()}
	if s.cfg.Stripe != nil {
		data["Restricted"], data["Live"] = s.cfg.Stripe.Restricted(), s.cfg.Stripe.Live()
	}
	return s.render(w, rs, "stripe", Page{Title: "Stripe", Nav: "stripe", Data: data})
}

func (s *Server) stripeSyncNow(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	msg, err := s.stripeSync(r.Context(), rs.user.Username)
	if err != nil {
		return s.redirect(w, r, rs, "/stripe", "Abruf fehlgeschlagen: "+err.Error())
	}
	return s.redirect(w, r, rs, "/stripe", msg)
}

func (s *Server) stripeSettingsSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	st, err := s.st.Settings()
	if err != nil {
		return err
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	st.StripeFrom = formDate(r, "stripe_from")
	st.StripeItemText = f("stripe_item_text")
	st.StripeDraftOnly = r.FormValue("stripe_draft_only") == "1"
	st.StripeSendMail = r.FormValue("stripe_send_mail") == "1"
	if c, ok := s.st.Category(f("stripe_category")); ok && c.Kind == "income" {
		st.StripeCategory = c.Key
	} else {
		st.StripeCategory = ""
	}
	if c, ok := s.st.Category(f("stripe_fee_category")); ok && c.Kind == "expense" && !c.NoInputTax {
		st.StripeFeeCategory = c.Key
	} else {
		st.StripeFeeCategory = ""
	}
	if len(st.StripeItemText) > 500 {
		return badRequest("Text zu lang")
	}
	if err := s.st.SaveSettings(st); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "stripe-einstellungen gespeichert", "", 0, "")
	msg := "Gespeichert."
	if state, err := s.st.StripeState(); err == nil && state.LastSyncAt != "" && st.StripeFrom != "" &&
		(state.FetchedFrom == "" || st.StripeFrom < state.FetchedFrom) {
		msg += " Beim nächsten Abruf werden die Bewegungen ab " + germanDay(st.StripeFrom) + " nachgeholt (schon Verarbeitetes wird erkannt; nachgeholte Rechnungen werden nicht per E-Mail verschickt)."
	}
	return s.redirect(w, r, rs, "/stripe", msg)
}

// stripeTxDone hakt eine zu prüfende Bewegung ab (nachdem sie von Hand erledigt wurde).
func (s *Server) stripeTxDone(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	t, err := s.st.StripeTx(r.PathValue("sid"))
	if err != nil {
		return err
	}
	if t.Status != "manual" {
		return badRequest("nur zu prüfende Bewegungen lassen sich abhaken")
	}
	t.Status = "done"
	if note := strings.TrimSpace(r.FormValue("note")); note != "" {
		if len(note) > 500 {
			return badRequest("Notiz zu lang")
		}
		t.Note += " · erledigt: " + note
	} else {
		t.Note += " · von Hand erledigt"
	}
	if err := s.st.SaveStripeTx(t); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "stripe-bewegung erledigt", "", 0, t.ID)
	return s.redirect(w, r, rs, "/stripe", "Erledigt.")
}

// stripeMail schickt eine aus Stripe angelegte Rechnung an den Kunden. Fehler
// landen auf der Prüfliste; die Rechnung bleibt gültig und kann von Hand versendet werden.
func (s *Server) stripeMail(ctx context.Context, snd stripeSend, settings store.Settings, actor string) {
	var problem string
	if inv, err := s.st.Invoice(snd.InvoiceID); err != nil {
		problem = err.Error()
	} else {
		problem = s.mailToCustomer(ctx, inv, settings, actor)
	}
	s.procMu.Lock()
	defer s.procMu.Unlock()
	t, err := s.st.StripeTx(snd.TxID)
	if err != nil {
		slog.Error("stripe-versand", "err", err)
		return
	}
	if problem != "" {
		t.Status, t.Note = "manual", t.Note+" · nicht versendet: "+problem+" – bitte von Hand senden"
	} else {
		t.Note += " und per E-Mail versendet"
	}
	if err := s.st.SaveStripeTx(t); err != nil {
		slog.Error("stripe-versand", "err", err)
	}
}

// stripeWebhook nimmt Benachrichtigungen von Stripe an. Geprüft wird nur die
// Signatur; dem Inhalt wird nicht vertraut – er stößt lediglich einen Abruf über
// die API an, der alles Weitere selbst ermittelt (jede Bewegung genau einmal).
func (s *Server) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Stripe == nil || s.cfg.StripeWebhook == "" {
		http.NotFound(w, r)
		return
	}
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "zu groß", http.StatusRequestEntityTooLarge)
		return
	}
	ev, err := stripe.VerifyWebhook(payload, r.Header.Get("Stripe-Signature"), s.cfg.StripeWebhook, time.Now())
	if err != nil {
		slog.Warn("stripe-webhook abgelehnt", "ip", s.clientIP(r))
		http.Error(w, "ungültige Signatur", http.StatusBadRequest)
		return
	}
	if ev.Livemode != s.cfg.Stripe.Live() {
		// Test-Benachrichtigung bei Live-Schlüssel oder umgekehrt: annehmen, aber nichts tun
		w.Write([]byte("ok"))
		return
	}
	s.st.StripeWebhookSeen(ev.Type)
	select {
	case s.stripeKick <- struct{}{}:
	default: // Abruf ist schon angestoßen
	}
	w.Write([]byte("ok"))
}

// stripeKickLoop ruft nach einer Benachrichtigung ab. Kurz gewartet wird, damit
// mehrere Benachrichtigungen einen Abruf ergeben; kommt nichts Neues (Stripe bucht
// manche Zahlungsarten leicht verzögert), wird einmal nachgefasst.
func (s *Server) stripeKickLoop(ctx context.Context) {
	wait := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stripeKick:
		}
		if !wait(s.stripeKickDelay) {
			return
		}
		select {
		case <-s.stripeKick:
		default:
		}
		res, err := s.stripeSyncRes(ctx, "stripe-webhook")
		if err == nil && res.New == 0 {
			if !wait(s.stripeRetry) {
				return
			}
			res, err = s.stripeSyncRes(ctx, "stripe-webhook")
		}
		if err != nil {
			slog.Error("stripe-abruf", "err", err)
		} else if res.New > 0 {
			slog.Info("stripe-abruf", "ergebnis", res.String())
		}
	}
}
