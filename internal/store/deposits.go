package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"billbird/internal/money"
)

// Abschlagsrechnungen und Schlussrechnung.
//
// Eine Abschlagsrechnung (DocType "deposit") ist eine gewöhnliche, festgeschriebene Rechnung über einen Teil des
// Entgelts vor oder während der Leistung. Die Schlussrechnung (DocType "final") führt die gesamte Leistung auf und
// zieht die Abschläge ab: je Abschlagsrechnung und Steuersatz eine feste Position mit dem negativen Betrag
// (invoice_items.deposit_id), so dass Umsatzsteuer und Zahlbetrag der Schlussrechnung nur noch den Rest erfassen
// (§ 14 Abs. 5 Satz 2 UStG). Die Positionen erzeugt applyDeposits beim Speichern, nie das Formular.

// DepositRef ist eine abgezogene Abschlagsrechnung mit ihren Beträgen (für die Aufstellung auf der Schlussrechnung).
type DepositRef struct {
	ID                             int64
	Number, IssueDate, Status      string
	NetCents, TaxCents, GrossCents int64
	PaidCents                      int64
}

func (i *Invoice) IsDeposit() bool { return i.Kind == "invoice" && i.DocType == "deposit" }
func (i *Invoice) IsFinal() bool   { return i.Kind == "invoice" && i.DocType == "final" }

// DocTypeLabel benennt die Belegart.
func DocTypeLabel(t string) string {
	switch t {
	case "deposit":
		return "Abschlagsrechnung"
	case "final":
		return "Schlussrechnung"
	}
	return "Rechnung"
}

// DepositTotals sind die Summen der abgezogenen Abschläge.
func (i *Invoice) DepositTotals() (net, tax, gross int64) {
	for _, d := range i.Deposits {
		net, tax, gross = net+d.NetCents, tax+d.TaxCents, gross+d.GrossCents
	}
	return
}

// OverallTotals ist die gesamte Leistung der Schlussrechnung: Restbetrag dieser Rechnung plus Abschläge. Bewusst
// aus den tatsächlich ausgewiesenen Beträgen zusammengesetzt (nicht neu gerundet), damit die Aufstellung
// centgenau aufgeht.
func (i *Invoice) OverallTotals() (net, tax, gross int64) {
	n, t, g := i.DepositTotals()
	return i.NetCents + n, i.TaxCents + t, i.GrossCents + g
}

func depositRefs(q querier, ids []int64) ([]DepositRef, error) {
	var out []DepositRef
	for _, id := range ids {
		var d DepositRef
		err := q.QueryRow(`SELECT i.id, COALESCE(i.number,''), i.issue_date, i.status, i.net_cents, i.tax_cents, i.gross_cents, `+paidSQL+`
			FROM invoices i WHERE i.id = ?`, id).Scan(&d.ID, &d.Number, &d.IssueDate, &d.Status, &d.NetCents, &d.TaxCents, &d.GrossCents, &d.PaidCents)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// finalUsing liefert die Nummer der festgeschriebenen, nicht stornierten Schlussrechnung (außer except), die die
// Abschlagsrechnung depositID abzieht; "" = keine.
func finalUsing(q querier, depositID, except int64) string {
	var num string
	q.QueryRow(`SELECT COALESCE(i.number,'') FROM invoice_items it JOIN invoices i ON i.id = it.invoice_id
		WHERE it.deposit_id = ? AND i.id <> ? AND i.kind = 'invoice' AND i.doc_type = 'final'
		AND i.finalized_at IS NOT NULL AND i.status <> 'cancelled' LIMIT 1`, depositID, except).Scan(&num)
	return num
}

// checkDeposit prüft, ob die Abschlagsrechnung id in der Schlussrechnung inv abgezogen werden darf.
func checkDeposit(tx querier, inv *Invoice, id int64) (*Invoice, error) {
	d, err := getInvoice(tx, id)
	if errors.Is(err, ErrNotFound) {
		return nil, invalidf("Abschlagsrechnung %d gibt es nicht", id)
	}
	if err != nil {
		return nil, err
	}
	switch {
	case !d.IsDeposit():
		return nil, invalidf("%s ist keine Abschlagsrechnung", orDraft(d.Number))
	case d.IsDraft():
		return nil, invalidf("die Abschlagsrechnung ist noch ein Entwurf – nur festgeschriebene Abschläge können abgezogen werden")
	case d.Status == "cancelled":
		return nil, invalidf("die Abschlagsrechnung %s ist storniert", d.Number)
	case d.CustomerID != inv.CustomerID || d.CustomerID == 0:
		return nil, invalidf("die Abschlagsrechnung %s gehört zu einem anderen Kunden", d.Number)
	case d.SmallBusiness != inv.SmallBusiness:
		return nil, invalidf("die Abschlagsrechnung %s wurde mit anderer Kleinunternehmer-Einstellung erstellt", d.Number)
	case d.Currency != inv.Currency && inv.Currency != "":
		return nil, invalidf("die Abschlagsrechnung %s hat eine andere Währung", d.Number)
	}
	if fin := finalUsing(tx, id, inv.ID); fin != "" {
		return nil, invalidf("die Abschlagsrechnung %s ist schon in der Schlussrechnung %s abgezogen", d.Number, fin)
	}
	return d, nil
}

// applyDeposits ersetzt die Abzugspositionen einer Schlussrechnung durch die der Abschläge in inv.DepositIDs
// (hinter den übrigen Positionen). Bei anderen Belegarten dürfen keine Abschläge angegeben sein.
func applyDeposits(tx querier, inv *Invoice) error {
	switch inv.DocType {
	case "", "deposit", "final":
	default:
		return invalidf("unbekannte Belegart")
	}
	if inv.DocType != "" && inv.Kind != "" && inv.Kind != "invoice" {
		return invalidf("Abschlags- und Schlussrechnungen gibt es nur als Rechnung")
	}
	if inv.DocType != "deposit" {
		inv.QuoteID = 0
	}
	items := inv.Items[:0:0]
	for _, it := range inv.Items {
		if it.DepositID == 0 {
			items = append(items, it)
		}
	}
	inv.Items, inv.Deposits = items, nil
	if inv.DocType != "final" {
		if len(inv.DepositIDs) > 0 {
			return invalidf("Abschläge lassen sich nur in einer Schlussrechnung abziehen")
		}
		return nil
	}
	if len(inv.DepositIDs) > 0 && inv.DiscountBP != 0 {
		return invalidf("eine Schlussrechnung mit abgezogenen Abschlägen kann keinen Rabatt auf die Gesamtsumme haben – bitte Positionsrabatte verwenden")
	}
	if len(inv.DepositIDs) > 50 {
		return invalidf("höchstens 50 Abschläge je Schlussrechnung")
	}
	var ids []int64
	for _, id := range inv.DepositIDs {
		if slices.Contains(ids, id) {
			continue
		}
		ids = append(ids, id)
		d, err := checkDeposit(tx, inv, id)
		if err != nil {
			return err
		}
		groups := d.TaxGroups()
		for _, g := range groups {
			desc := fmt.Sprintf("Abzüglich Abschlagsrechnung %s vom %s", d.Number, germanDate(d.IssueDate))
			if len(groups) > 1 {
				desc += " (Anteil " + money.Rate(g.RateBP) + " USt.)"
			}
			price := g.Base // netto je Satz, wie in der Abschlagsrechnung ausgewiesen
			if inv.PricesGross && !inv.SmallBusiness {
				price = g.Base + g.Tax
			}
			inv.Items = append(inv.Items, Item{Description: desc, QtyMilli: 1000, PriceCents: -price, RateBP: g.RateBP, DepositID: d.ID})
		}
	}
	inv.DepositIDs = ids
	refs, err := depositRefs(tx, ids)
	inv.Deposits = refs
	return err
}

// checkDepositsAtFinalize prüft die Abschläge beim Festschreiben erneut (inzwischen storniert, anderswo abgezogen?).
func checkDepositsAtFinalize(tx querier, inv *Invoice) error {
	if inv.DocType != "final" {
		return nil
	}
	for _, id := range inv.DepositIDs {
		if _, err := checkDeposit(tx, inv, id); err != nil {
			return err
		}
	}
	return nil
}

// AvailableDeposits sind die festgeschriebenen, nicht stornierten Abschlagsrechnungen eines Kunden, die noch in
// keiner (festgeschriebenen) Schlussrechnung abgezogen sind – außer in forInvoice selbst.
func (s *Store) AvailableDeposits(customerID, forInvoice int64) ([]DepositRef, error) {
	rows, err := s.db.Query(`SELECT i.id FROM invoices i WHERE i.kind = 'invoice' AND i.doc_type = 'deposit'
		AND i.finalized_at IS NOT NULL AND i.status <> 'cancelled' AND i.customer_id = ? ORDER BY i.issue_date, i.number`, customerID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var free []int64
	for _, id := range ids {
		if finalUsing(s.db, id, forInvoice) == "" {
			free = append(free, id)
		}
	}
	return depositRefs(s.db, free)
}

// FinalOf liefert ID und Nummer der festgeschriebenen, nicht stornierten Schlussrechnung, die die Abschlagsrechnung abzieht.
func (s *Store) FinalOf(depositID int64) (int64, string) {
	var id int64
	var num string
	s.db.QueryRow(`SELECT i.id, COALESCE(i.number,'') FROM invoice_items it JOIN invoices i ON i.id = it.invoice_id
		WHERE it.deposit_id = ? AND i.kind = 'invoice' AND i.doc_type = 'final' AND i.status <> 'cancelled'
		ORDER BY i.finalized_at IS NULL, i.id LIMIT 1`, depositID).Scan(&id, &num)
	return id, num
}

// QuoteDeposits sind die (nicht stornierten) Abschlagsrechnungen zu einem Angebot, auch Entwürfe.
func (s *Store) QuoteDeposits(quoteID int64) ([]Invoice, error) {
	rows, err := s.db.Query("SELECT id FROM invoices WHERE quote_id = ? AND doc_type = 'deposit' AND status <> 'cancelled' ORDER BY id", quoteID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var out []Invoice
	for _, id := range ids {
		inv, err := s.Invoice(id)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	return out, nil
}

// DepositFromQuote legt den Entwurf einer Abschlagsrechnung über pctBP (Basispunkte, 30 % = 3000) eines
// Angebots an: je Steuersatz des Angebots eine Position mit dem anteiligen Betrag (kaufmännisch gerundet).
func (s *Store) DepositFromQuote(quoteID, pctBP int64) (*Invoice, error) {
	if pctBP <= 0 || pctBP >= 10000 {
		return nil, invalidf("Der Abschlag muss über 0 und unter 100 %% liegen.")
	}
	var out *Invoice
	err := s.withTx(func(tx *sql.Tx) error {
		q, err := getQuote(tx, quoteID)
		if err != nil {
			return err
		}
		switch {
		case q.FinalizedAt == "":
			return invalidf("Das Angebot ist noch ein Entwurf.")
		case q.Status == "invoiced":
			return invalidf("Aus diesem Angebot gibt es schon die Rechnung.")
		case q.Status == "declined":
			return invalidf("Das Angebot wurde abgelehnt.")
		}
		set, err := loadSettings(tx)
		if err != nil {
			return err
		}
		inv := &Invoice{Kind: "invoice", DocType: "deposit", QuoteID: q.ID, Source: "manual", Currency: "EUR", CustomerID: q.CustomerID,
			CustNumber: q.CustNumber, CustName: q.CustName, CustContact: q.CustContact, CustStreet: q.CustStreet, CustZip: q.CustZip,
			CustCity: q.CustCity, CustCountry: q.CustCountry, CustEmail: q.CustEmail, CustVatID: q.CustVatID, CustBuyerRef: q.CustBuyerRef, CustFields: q.CustFields,
			Subject: strings.TrimSpace("Abschlagsrechnung " + q.Subject), Category: q.Category,
			Intro: set.IntroText, Closing: set.ClosingText, SmallBusiness: set.SmallBusiness, PricesGross: q.PricesGross && !set.SmallBusiness}
		inv.ApplyTerms(TermsFor(nil, set))
		inv.TaxExemptCode, inv.TaxExemptNote = set.TaxExemptCode, set.TaxExemptNote
		if q.CustomerID > 0 {
			if c, err := scanCustomer(tx.QueryRow("SELECT "+customerCols+" FROM customers WHERE id = ?", q.CustomerID)); err == nil {
				inv.ApplyCustomer(c)
				inv.ApplyTerms(TermsFor(c, set))
			}
		}
		groups := q.TaxGroups()
		for _, g := range groups {
			base := g.Base // netto nach Rabatt
			if inv.PricesGross {
				base = g.Base + g.Tax
			}
			if inv.SmallBusiness {
				base = g.Base + g.Tax // Kleinunternehmer: der Kunde zahlt den Betrag des Angebots
			}
			desc := fmt.Sprintf("Abschlag %s auf Angebot %s vom %s", money.Rate(pctBP), q.Number, germanDate(q.IssueDate))
			if len(groups) > 1 && !inv.SmallBusiness {
				desc += " (Anteil " + money.Rate(g.RateBP) + " USt.)"
			}
			inv.Items = append(inv.Items, Item{Description: desc, QtyMilli: 1000, PriceCents: money.RoundDiv(base*pctBP, 10000), RateBP: g.RateBP})
		}
		if err := insertInvoice(tx, inv); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO project_docs(kind, doc_id, project_id)
			SELECT 'invoice', ?, project_id FROM project_docs WHERE kind = 'quote' AND doc_id = ?`, inv.ID, q.ID); err != nil {
			return err
		}
		out = inv
		return nil
	})
	return out, err
}

// quoteDepositIDs: festgeschriebene, nicht stornierte und noch nicht abgezogene Abschläge eines Angebots.
func quoteDepositIDs(tx querier, quoteID int64) ([]int64, error) {
	rows, err := tx.Query(`SELECT id FROM invoices WHERE quote_id = ? AND doc_type = 'deposit' AND finalized_at IS NOT NULL
		AND status <> 'cancelled' ORDER BY issue_date, number`, quoteID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	var free []int64
	for _, id := range ids {
		if finalUsing(tx, id, 0) == "" {
			free = append(free, id)
		}
	}
	return free, nil
}
