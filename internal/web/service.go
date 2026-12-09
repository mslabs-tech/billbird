package web

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"billbird/internal/invoice"
	"billbird/internal/mail"
	"billbird/internal/money"
	"billbird/internal/store"
)

func (s *Server) finalize(id int64, actor string) (*store.Invoice, error) {
	inv, err := s.st.Finalize(id, invoice.Render)
	if err != nil {
		return nil, err
	}
	s.st.Audit(actor, "festgeschrieben", "invoice", inv.ID, inv.Number+" "+money.EUR(inv.GrossCents))
	return inv, nil
}

type processResult struct {
	Matched, Partial, Created, Finalized int
	ReceiptsMatched, ReceiptsCreated     int
	ReceiptsLearned                      int
	Sent                                 int
	Warnings                             []string
	send                                 []int64 // Rechnungen aus Regeln mit automatischem Versand
}

func (p processResult) String() string {
	if p.Matched == 0 && p.Partial == 0 && p.Created == 0 && p.ReceiptsMatched == 0 && p.ReceiptsCreated == 0 && p.ReceiptsLearned == 0 && len(p.Warnings) == 0 {
		return "Keine neuen Zuordnungen."
	}
	s := fmt.Sprintf("%d Zahlung(en) offenen Rechnungen zugeordnet, %d Rechnung(en) aus Regeln erzeugt (%d festgeschrieben).", p.Matched, p.Created, p.Finalized)
	if p.Partial > 0 {
		s += fmt.Sprintf(" %d Teilzahlung(en) erfasst.", p.Partial)
	}
	if p.Sent > 0 {
		s += fmt.Sprintf(" %d Rechnung(en) per E-Mail versendet.", p.Sent)
	}
	if p.ReceiptsMatched+p.ReceiptsCreated > 0 {
		s += fmt.Sprintf(" %d Abbuchung(en) Belegen zugeordnet, %d Beleg(e) aus Ausgaberegeln erzeugt.", p.ReceiptsMatched, p.ReceiptsCreated)
	}
	if p.ReceiptsLearned > 0 {
		s += fmt.Sprintf(" %d Buchung(en) nach gelernten Mustern verbucht.", p.ReceiptsLearned)
	}
	if len(p.Warnings) > 0 {
		s += " Hinweise: " + strings.Join(p.Warnings, " · ")
	}
	return s
}

// processTransactions gleicht neue Zahlungseingänge ab:
//  1. Rechnungsnummer im Verwendungszweck und Betrag bis zum offenen Betrag → Zahlung
//     (voll = bezahlt, weniger = Teilzahlung).
//  2. Sonst: erste passende Regel erzeugt eine Rechnung über den Betrag.
//
// Rechnungen aus Regeln mit automatischem Versand werden erst nach der Verarbeitung
// verschickt (ohne Sperre, SMTP kann dauern). Ein Fehler beim Versand bricht nichts ab:
// Die Rechnung bleibt gültig, steht im Versandprotokoll und kann von Hand versendet werden.
func (s *Server) processTransactions(ctx context.Context, actor string) (processResult, error) {
	res, err := s.processLocked(actor)
	if err != nil {
		return res, err
	}
	if len(res.send) == 0 {
		return res, nil
	}
	settings, err := s.st.Settings()
	if err != nil {
		return res, err
	}
	for _, id := range res.send {
		inv, err := s.st.Invoice(id)
		if err != nil {
			return res, err
		}
		if problem := s.mailToCustomer(ctx, inv, settings, actor); problem != "" {
			res.Warnings = append(res.Warnings, "Rechnung "+inv.Number+" nicht versendet: "+problem+" – bitte von Hand senden")
			if err := s.st.AddPendingSend(inv.ID, problem); err != nil {
				return res, err
			}
			continue
		}
		res.Sent++
	}
	return res, nil
}

// mailToCustomer schickt eine festgeschriebene Rechnung mit den E-Mail-Vorlagen an die
// E-Mail-Adresse auf der Rechnung. Liefert "" bei Erfolg, sonst den Grund.
func (s *Server) mailToCustomer(ctx context.Context, inv *store.Invoice, settings store.Settings, actor string) string {
	if !s.cfg.Mail.Enabled() {
		return "E-Mail-Versand ist nicht eingerichtet"
	}
	if strings.TrimSpace(inv.CustEmail) == "" {
		return "keine E-Mail-Adresse des Kunden"
	}
	to, err := mail.ParseAddressList(inv.CustEmail)
	if err != nil {
		return err.Error()
	}
	subject, body := mailTexts(inv, settings)
	if err := s.sendInvoice(ctx, inv, envelope{To: to, Subject: subject, Body: body}, actor); err != nil {
		return "Versand fehlgeschlagen: " + err.Error()
	}
	return ""
}

// processLocked ist der Abgleich selbst unter procMu.
func (s *Server) processLocked(actor string) (processResult, error) {
	s.procMu.Lock()
	defer s.procMu.Unlock()
	var res processResult
	txs, err := s.st.Transactions("new", 0, 5000)
	if err != nil {
		return res, err
	}
	// chronologisch: bei Teilzahlungen ist die Rechnung am Tag der letzten Zahlung bezahlt
	sort.SliceStable(txs, func(a, b int) bool {
		if txs[a].BookingDate != txs[b].BookingDate {
			return txs[a].BookingDate < txs[b].BookingDate
		}
		return txs[a].ID < txs[b].ID
	})
	if len(txs) == 0 {
		return res, nil
	}
	open, err := s.st.Invoices(store.InvoiceFilter{Status: "open", Kind: "invoice"})
	if err != nil {
		return res, err
	}
	rules, err := s.st.Rules()
	if err != nil {
		return res, err
	}
	settings, err := s.st.Settings()
	if err != nil {
		return res, err
	}
	unpaid, err := s.st.Receipts(store.ReceiptFilter{Kind: "expense", Status: "unpaid", Limit: -1})
	if err != nil {
		return res, err
	}
	expRules, err := s.st.ExpenseRules()
	if err != nil {
		return res, err
	}
	var learner *store.Learner
	if !settings.NoAutoLearn {
		if learner, err = s.st.Learner(); err != nil {
			return res, err
		}
	}
	used := map[int64]bool{}
	usedReceipt := map[int64]bool{}
	if s.cfg.Stripe != nil {
		s.matchStripePayouts(actor)
	}
outer:
	for i := range txs {
		tx := &txs[i]
		// Auszahlungen von Stripe sind Geldtransit: nie als Rechnungszahlung oder Beleg deuten
		if s.cfg.Stripe != nil && isStripeTransfer(tx) {
			continue
		}
		if tx.AmountCents < 0 {
			if err := s.matchExpense(tx, unpaid, usedReceipt, expRules, learner, settings, actor, &res); err != nil {
				return res, err
			}
			continue
		}
		if tx.AmountCents == 0 {
			continue
		}
		// Rechnungsnummer im Verwendungszweck: voller offener Betrag oder Teilzahlung
		for k := range open {
			inv := &open[k]
			rest := inv.OpenCents()
			if used[inv.ID] || rest <= 0 || tx.AmountCents > rest || !containsNumber(tx.Purpose, inv.Number) {
				continue
			}
			if err := s.st.LinkTransaction(tx.ID, inv.ID, 0); err != nil {
				return res, err
			}
			if _, err := s.st.AddPayment(inv.ID, tx.BookingDate, tx.AmountCents, tx.ID, "bank", ""); err != nil {
				return res, err
			}
			inv.PaidCents += tx.AmountCents
			// rechtzeitig mit Skontoabzug gezahlt: Rest als Skonto ausbuchen
			if inv.SkontoFits() && inv.SkontoInTime(tx.BookingDate) {
				d, err := s.st.ApplySkonto(inv.ID, "automatisch beim Bankabgleich")
				if err != nil {
					return res, err
				}
				inv.Status = "paid"
				used[inv.ID] = true
				res.Matched++
				s.st.Audit(actor, "zahlung mit skonto zugeordnet", "invoice", inv.ID,
					fmt.Sprintf("Buchung %d, Skonto %s", tx.ID, money.EUR(d.AmountCents)))
				continue outer
			}
			if inv.OpenCents() == 0 {
				used[inv.ID] = true
				res.Matched++
				s.st.Audit(actor, "zahlung automatisch zugeordnet", "invoice", inv.ID, fmt.Sprintf("Buchung %d", tx.ID))
			} else {
				res.Partial++
				s.st.Audit(actor, "teilzahlung automatisch zugeordnet", "invoice", inv.ID, fmt.Sprintf("Buchung %d, %s", tx.ID, money.EUR(tx.AmountCents)))
			}
			continue outer
		}
		ruled := false
		for k := range rules {
			rule := &rules[k]
			if !rule.Matches(tx) {
				continue
			}
			ruled = true
			inv, warn, err := s.invoiceFromRule(rule, tx, settings, actor)
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Regel %q: %v", rule.Name, err))
				break
			}
			res.Created++
			if warn != "" {
				res.Warnings = append(res.Warnings, warn)
			}
			if inv.FinalizedAt != "" {
				res.Finalized++
				if rule.AutoSend {
					res.send = append(res.send, inv.ID)
				}
			}
			break
		}
		if !ruled && learner != nil && !matchesOpenAmount(open, used, tx.AmountCents) {
			// gelernte sonstige Einnahme (z. B. Werbeerlöse): nur eindeutige Vorschläge
			if sg := learner.Suggest(tx); sg.Confident {
				if _, err := s.receiptFromSuggestion(tx, sg, settings, actor); err != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("Gelernte Zuordnung für %s: %v", tx.Counterparty, err))
				} else {
					res.ReceiptsLearned++
				}
			}
		}
	}
	return res, nil
}

var monthNames = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}

func ruleText(tpl string, tx *store.BankTx) string {
	d, _ := time.Parse("2006-01-02", tx.BookingDate)
	return strings.NewReplacer(
		"{zweck}", tx.Purpose,
		"{auftraggeber}", tx.Counterparty,
		"{monat}", monthNames[d.Month()-1]+" "+d.Format("2006"),
		"{datum}", d.Format("02.01.2006"),
	).Replace(tpl)
}

func (s *Server) invoiceFromRule(rule *store.Rule, tx *store.BankTx, settings store.Settings, actor string) (*store.Invoice, string, error) {
	c, err := s.st.Customer(rule.CustomerID)
	if err != nil {
		return nil, "", err
	}
	inv := s.newDraft(settings)
	inv.ApplyCustomer(c)
	inv.Source = "bank"
	inv.Category = rule.Category
	if inv.Category == "" {
		inv.Category = s.st.CustomerCategory(rule.CustomerID)
	}
	// Rechnungsdatum = Ausstellungstag (heute), nicht der Buchungstag: der Import kann Wochen
	// später sein, und eine rückdatierte Rechnung stünde außer der Reihe der Nummern.
	inv.IssueDate = store.Today()
	inv.ServiceFrom, inv.ServiceTo = rule.ServiceRange(tx.BookingDate)
	inv.PaidAt = tx.BookingDate
	inv.Closing = settings.ClosingPaid
	rate := rule.RateBP
	net, exact := tx.AmountCents, true
	if !settings.SmallBusiness {
		net, exact = money.NetFromGross(tx.AmountCents, rate)
	}
	inv.Items = []store.Item{{Description: ruleText(rule.Description, tx), QtyMilli: 1000, Unit: rule.Unit, PriceCents: net, RateBP: rate}}
	if err := s.st.CreateDraft(inv); err != nil {
		return nil, "", err
	}
	if err := s.st.LinkTransaction(tx.ID, inv.ID, rule.ID); err != nil {
		return nil, "", err
	}
	s.st.Audit(actor, "entwurf aus regel", "invoice", inv.ID, rule.Name)
	warn := ""
	if !exact {
		warn = fmt.Sprintf("%s von %s lässt sich mit %s USt. nicht centgenau abbilden – Entwurf bitte prüfen", money.EUR(tx.AmountCents), tx.Counterparty, money.Rate(rate))
		return inv, warn, nil
	}
	if rule.AutoFinalize {
		fin, err := s.finalize(inv.ID, actor)
		if err != nil {
			return inv, "Festschreiben fehlgeschlagen: " + err.Error(), nil
		}
		return fin, "", nil
	}
	return inv, "", nil
}

// containsNumber sucht eine Rechnungsnummer im Verwendungszweck, unabhängig
// von Leer- und Trennzeichen ("RE-2026-0001" findet auch "RE 2026 0001").
func containsNumber(purpose, number string) bool {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToUpper(r)
			}
			return -1
		}, s)
	}
	p, n := clean(purpose), clean(number)
	if n == "" {
		return false
	}
	for start := 0; ; {
		i := strings.Index(p[start:], n)
		if i < 0 {
			return false
		}
		end := start + i + len(n)
		if end >= len(p) || !unicode.IsDigit(rune(p[end])) { // RE20260001 darf nicht RE202600012 treffen
			return true
		}
		start += i + 1
	}
}

// matchExpense ordnet eine Abbuchung einem offenen Beleg zu (gleicher Betrag und
// Lieferant im Empfänger oder Belegnummer im Verwendungszweck) oder legt über eine
// Ausgaberegel einen Beleg an.
func (s *Server) matchExpense(tx *store.BankTx, unpaid []store.Receipt, used map[int64]bool, rules []store.ExpenseRule,
	learner *store.Learner, settings store.Settings, actor string, res *processResult) error {
	for _, rc := range unpaid {
		if used[rc.ID] || rc.GrossCents != -tx.AmountCents {
			continue
		}
		if !supplierMatches(rc.Supplier, tx.Counterparty) && !(rc.ExternalNo != "" && containsNumber(tx.Purpose, rc.ExternalNo)) {
			continue
		}
		if err := s.st.LinkTransactionReceipt(tx.ID, rc.ID); err != nil {
			return err
		}
		if err := s.st.SetReceiptPaid(rc.ID, tx.BookingDate, "bank"); err != nil {
			return err
		}
		used[rc.ID] = true
		res.ReceiptsMatched++
		s.st.Audit(actor, "abbuchung automatisch zugeordnet", "receipt", rc.ID, fmt.Sprintf("Buchung %d", tx.ID))
		return nil
	}
	for k := range rules {
		rule := &rules[k]
		if !rule.Matches(tx) {
			continue
		}
		cat, _ := s.st.Category(rule.Category)
		gross := -tx.AmountCents
		rate := rule.RateBP
		if cat.NoInputTax || s.smallBusinessOn(tx.BookingDate, settings) {
			rate = 0
		}
		net, _ := money.NetFromGross(gross, rate)
		desc := rule.Description
		if desc == "" {
			desc = "{zweck}"
		}
		supplier := rule.Supplier
		if supplier == "" {
			supplier = tx.Counterparty
		}
		rc := &store.Receipt{Kind: "expense", Date: tx.BookingDate, Supplier: supplier, Description: ruleText(desc, tx),
			Category: rule.Category, NetCents: net, TaxCents: gross - net, GrossCents: gross,
			PaidAt: tx.BookingDate, PaymentMethod: "bank", Source: "rule", Notes: "Automatisch aus Regel „" + rule.Name + "“",
			SupplierIBAN: tx.IBAN}
		if err := s.st.SaveReceipt(rc); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Ausgaberegel %q: %v", rule.Name, err))
			return nil
		}
		if err := s.st.LinkTransactionReceipt(tx.ID, rc.ID); err != nil {
			return err
		}
		res.ReceiptsCreated++
		s.st.Audit(actor, "beleg aus regel", "receipt", rc.ID, rule.Name)
		return nil
	}
	if learner == nil {
		return nil
	}
	if sg := learner.Suggest(tx); sg.Confident {
		if _, err := s.receiptFromSuggestion(tx, sg, settings, actor); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Gelernte Zuordnung für %s: %v", tx.Counterparty, err))
			return nil
		}
		res.ReceiptsLearned++
	}
	return nil
}

// matchesOpenAmount: Eine offene Rechnung erwartet genau diesen Betrag. Dann wird ein
// Eingang nicht automatisch als gelernte sonstige Einnahme verbucht, sondern bleibt
// zum Zuordnen in der Bankliste (die Zahlung könnte zur Rechnung gehören).
func matchesOpenAmount(open []store.Invoice, used map[int64]bool, cents int64) bool {
	for k := range open {
		if !used[open[k].ID] && open[k].OpenCents() == cents {
			return true
		}
	}
	return false
}

// receiptFromSuggestion legt für eine Bankbuchung einen bezahlten Beleg nach
// einem gelernten Vorschlag an und verknüpft beide.
func (s *Server) receiptFromSuggestion(tx *store.BankTx, sg store.Suggestion, settings store.Settings, actor string) (*store.Receipt, error) {
	cat, ok := s.st.Category(sg.Category)
	if !ok {
		return nil, fmt.Errorf("Kategorie %q fehlt", sg.Category)
	}
	kind, gross := "expense", -tx.AmountCents
	if tx.AmountCents > 0 {
		kind, gross = "income", tx.AmountCents
	}
	rate := sg.RateBP
	if cat.NoInputTax || s.smallBusinessOn(tx.BookingDate, settings) {
		rate = 0
	}
	net, _ := money.NetFromGross(gross, rate)
	supplier, desc := sg.Supplier, tx.Purpose
	if supplier == "" {
		supplier = tx.Counterparty
	}
	if strings.TrimSpace(desc) == "" {
		desc = sg.Description
	}
	rc := &store.Receipt{Kind: kind, Date: tx.BookingDate, Supplier: supplier, Description: desc, Category: sg.Category,
		NetCents: net, TaxCents: gross - net, GrossCents: gross, PaidAt: tx.BookingDate, PaymentMethod: "bank", Source: "learned",
		Notes: "Automatisch zugeordnet: " + sg.Basis() + ".", SupplierIBAN: tx.IBAN}
	if err := s.st.SaveReceipt(rc); err != nil {
		return nil, err
	}
	if err := s.st.LinkTransactionReceipt(tx.ID, rc.ID); err != nil {
		return nil, err
	}
	s.st.Audit(actor, "beleg gelernt", "receipt", rc.ID, cat.Label+" · "+sg.Basis())
	return rc, nil
}

// supplierMatches: das erste markante Wort des Lieferanten steckt im Empfängernamen.
func supplierMatches(supplier, counterparty string) bool {
	cp := strings.ToLower(counterparty)
	for _, w := range strings.Fields(strings.ToLower(supplier)) {
		w = strings.Trim(w, ".,;:-&()")
		if len(w) < 4 || w == "gmbh" || w == "mbh" || w == "gbr" || w == "ohg" || w == "kg" {
			continue
		}
		return strings.Contains(cp, w)
	}
	return false
}
