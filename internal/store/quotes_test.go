package store

import (
	"strings"
	"testing"
)

func fakeQuotePDF(q *Quote, seller Settings) ([]byte, error) { return []byte("%PDF " + q.Number), nil }

func quoteDraft(t *testing.T, st *Store, issue, valid string, small bool, items ...Item) *Quote {
	t.Helper()
	q := &Quote{ValidUntil: valid}
	q.CustName, q.CustStreet, q.CustZip, q.CustCity, q.CustCountry = "Kunde GmbH", "Weg 1", "54321", "Köln", "DE"
	q.IssueDate, q.SmallBusiness, q.Subject, q.Items = issue, small, "Website-Relaunch", items
	if err := st.SaveQuoteDraft(q); err != nil {
		t.Fatal(err)
	}
	return q
}

var beratung = Item{Description: "Beratung", QtyMilli: 3000, Unit: "Std.", PriceCents: 3333, RateBP: 1900} // 3 × 33,33 = 99,99

// Ausstellen: eigener Nummernkreis je Jahr, Gültigkeit aus den Einstellungen (30 Tage, über den Jahreswechsel),
// Beträge 99,99 + 19 % (18,9981 → 19,00) = 118,99.
func TestQuoteIssue(t *testing.T) {
	st := invoiceStore(t, false)
	q := quoteDraft(t, st, "2026-12-07", "", false, beratung)
	if q.Status != "draft" || q.NetCents != 9999 || q.TaxCents != 1900 || q.GrossCents != 11899 {
		t.Fatalf("Entwurf: %s %d/%d/%d", q.Status, q.NetCents, q.TaxCents, q.GrossCents)
	}
	got, err := st.IssueQuote(q.ID, fakeQuotePDF)
	if err != nil {
		t.Fatal(err)
	}
	if got.Number != "AN-2026-0001" || got.Status != "open" || got.ValidUntil != "2027-01-06" {
		t.Errorf("ausgestellt: %s %s %s", got.Number, got.Status, got.ValidUntil)
	}
	if pdf, _ := st.QuotePDF(q.ID); string(pdf) != "%PDF AN-2026-0001" {
		t.Errorf("PDF %q", pdf)
	}
	if _, err := st.IssueQuote(q.ID, fakeQuotePDF); !isValidation(err) {
		t.Errorf("zweimal ausgestellt: %v", err)
	}
	q2 := quoteDraft(t, st, "2026-12-31", "2027-01-15", false, beratung)
	if g, _ := st.IssueQuote(q2.ID, fakeQuotePDF); g.Number != "AN-2026-0002" || g.ValidUntil != "2027-01-15" {
		t.Errorf("zweites: %+v", g)
	}
	q3 := quoteDraft(t, st, "2027-01-02", "", false, beratung)
	if g, _ := st.IssueQuote(q3.ID, fakeQuotePDF); g.Number != "AN-2027-0001" {
		t.Errorf("neues Jahr: %s", g.Number)
	}
	// Angebote sind keine Rechnungen: kein Rechnungsnummernkreis, keine EÜR, keine offenen Posten
	if list, _ := st.Invoices(InvoiceFilter{}); len(list) != 0 {
		t.Errorf("Rechnungen: %d", len(list))
	}
	if s, _ := st.Stats("2026"); s.OpenCents != 0 || s.OpenCount != 0 {
		t.Errorf("Übersicht: %+v", s)
	}
	inv := finalized(t, st, "2026-12-07", beratung)
	if inv.Number != "RE-2026-0001" {
		t.Errorf("Rechnungsnummer: %s", inv.Number)
	}
}

func TestQuoteValidation(t *testing.T) {
	st := invoiceStore(t, false)
	bad := &Quote{ValidUntil: "2026-12-01"}
	bad.CustName, bad.IssueDate, bad.Items = "X", "2026-12-07", []Item{beratung}
	if err := st.SaveQuoteDraft(bad); !isValidation(err) {
		t.Errorf("gültig vor Datum: %v", err)
	}
	bad.ValidUntil = "2026-02-30"
	if err := st.SaveQuoteDraft(bad); !isValidation(err) {
		t.Errorf("Datum: %v", err)
	}
	bad.ValidUntil, bad.Items = "", []Item{{Description: "", QtyMilli: 1000, PriceCents: 100}}
	if err := st.SaveQuoteDraft(bad); !isValidation(err) {
		t.Errorf("ohne Beschreibung: %v", err)
	}
	empty := quoteDraft(t, st, "", "", false)
	if _, err := st.IssueQuote(empty.ID, fakeQuotePDF); !isValidation(err) {
		t.Errorf("ohne Positionen: %v", err)
	}
	// Kleinunternehmer-Einstellung seit dem Entwurf geändert
	q := quoteDraft(t, st, "", "", false, beratung)
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	if _, err := st.IssueQuote(q.ID, fakeQuotePDF); !isValidation(err) {
		t.Errorf("Kleinunternehmer geändert: %v", err)
	}
	// nach erneutem Speichern als Kleinunternehmer: keine Steuer, 99,99 brutto
	q.SmallBusiness = true
	if err := st.SaveQuoteDraft(q); err != nil {
		t.Fatal(err)
	}
	g, err := st.IssueQuote(q.ID, fakeQuotePDF)
	if err != nil || g.TaxCents != 0 || g.GrossCents != 9999 || g.Items[0].RateBP != 0 {
		t.Errorf("Kleinunternehmer: %v %+v", err, g)
	}
	if err := st.DeleteQuoteDraft(empty.ID); err != nil {
		t.Errorf("Entwurf löschen: %v", err)
	}
	if err := st.DeleteQuoteDraft(q.ID); !isValidation(err) {
		t.Errorf("ausgestelltes gelöscht: %v", err)
	}
}

// Ausgestellte Angebote sind unveränderlich (Trigger), nur Status, Rechnung und Versand ändern sich.
func TestQuoteImmutable(t *testing.T) {
	st := invoiceStore(t, false)
	q := quoteDraft(t, st, "2026-12-07", "", false, beratung)
	st.IssueQuote(q.ID, fakeQuotePDF)
	for _, sql := range []string{
		"UPDATE quotes SET subject = 'x' WHERE id = ?",
		"UPDATE quotes SET gross_cents = 1 WHERE id = ?",
		"UPDATE quotes SET valid_until = '2030-01-01' WHERE id = ?",
		"UPDATE quotes SET pdf = x'00' WHERE id = ?",
		"UPDATE quotes SET discount_bp = 1000 WHERE id = ?",
		"UPDATE quote_items SET discount_bp = 1000 WHERE quote_id = ?",
		"DELETE FROM quotes WHERE id = ?",
		"UPDATE quote_items SET unit_price_cents = 1 WHERE quote_id = ?",
		"DELETE FROM quote_items WHERE quote_id = ?",
		"INSERT INTO quote_items(quote_id, pos, description, quantity_milli, unit_price_cents, tax_rate_bp, net_cents) VALUES(?, 2, 'x', 1000, 1, 0, 1)",
	} {
		if _, err := st.db.Exec(sql, q.ID); err == nil {
			t.Errorf("erlaubt: %s", sql)
		}
	}
	q.Subject = "geändert"
	if err := st.SaveQuoteDraft(q); !isValidation(err) {
		t.Errorf("ausgestelltes gespeichert: %v", err)
	}
	if err := st.MarkQuoteSent(q.ID); err != nil {
		t.Fatal(err)
	}
	if g, _ := st.Quote(q.ID); g.SentAt == "" || g.Subject != "Website-Relaunch" {
		t.Errorf("%+v", g)
	}
}

// Status und Umwandlung in eine Rechnung.
func TestQuoteToInvoice(t *testing.T) {
	st := invoiceStore(t, false)
	q := quoteDraft(t, st, "2026-12-07", "2026-12-20", false, beratung,
		Item{Description: "Buch", QtyMilli: 1500, Unit: "Stück", PriceCents: 33, RateBP: 700}) // 1,5 × 0,33 = 0,495 → 0,50; 7 % = 0,035 → 0,04
	if _, err := st.QuoteToInvoice(q.ID); !isValidation(err) {
		t.Errorf("Entwurf berechnet: %v", err)
	}
	st.IssueQuote(q.ID, fakeQuotePDF)
	if err := st.SetQuoteStatus(q.ID, "declined"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.QuoteToInvoice(q.ID); !isValidation(err) {
		t.Errorf("abgelehnt berechnet: %v", err)
	}
	if err := st.SetQuoteStatus(q.ID, "accepted"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetQuoteStatus(q.ID, "invoiced"); !isValidation(err) {
		t.Errorf("Status von Hand auf berechnet: %v", err)
	}
	inv, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 99,99 + 0,50 = 100,49 netto; 19,00 + 0,04 = 19,04 USt; 119,53 brutto
	if !inv.IsDraft() || inv.NetCents != 10049 || inv.TaxCents != 1904 || inv.GrossCents != 11953 || len(inv.Items) != 2 ||
		inv.Items[1].Unit != "Stück" || inv.Subject != "Website-Relaunch" || inv.CustName != "Kunde GmbH" {
		t.Fatalf("Rechnungsentwurf: %+v", inv)
	}
	g, _ := st.Quote(q.ID)
	if g.Status != "invoiced" || g.InvoiceID != inv.ID {
		t.Errorf("Angebot: %s %d", g.Status, g.InvoiceID)
	}
	if of, _ := st.QuoteOf(inv.ID); of == nil || of.ID != q.ID {
		t.Errorf("QuoteOf: %+v", of)
	}
	if _, err := st.QuoteToInvoice(q.ID); !isValidation(err) {
		t.Errorf("zweimal berechnet: %v", err)
	}
	if err := st.SetQuoteStatus(q.ID, "open"); !isValidation(err) {
		t.Errorf("berechnetes wieder offen: %v", err)
	}
	// Rechnungsentwurf gelöscht → Angebot wieder angenommen und erneut berechenbar
	if err := st.DeleteDraft(inv.ID); err != nil {
		t.Fatal(err)
	}
	if g, _ := st.Quote(q.ID); g.Status != "accepted" || g.InvoiceID != 0 {
		t.Errorf("nach Löschen: %s %d", g.Status, g.InvoiceID)
	}
	inv2, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	// festgeschriebene Rechnung bleibt mit dem Angebot verknüpft
	fin, err := st.Finalize(inv2.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := st.Quote(q.ID); g.InvoiceNumber != fin.Number || !strings.HasPrefix(fin.Number, "RE-") {
		t.Errorf("Verknüpfung: %q %q", g.InvoiceNumber, fin.Number)
	}
}

func TestQuoteFilterExpired(t *testing.T) {
	st := invoiceStore(t, false)
	old := quoteDraft(t, st, "2026-01-05", "2026-02-04", false, beratung)
	st.IssueQuote(old.ID, fakeQuotePDF)
	future := quoteDraft(t, st, Today(), "", false, beratung)
	st.IssueQuote(future.ID, fakeQuotePDF)
	quoteDraft(t, st, "", "", false, beratung)
	exp, _ := st.Quotes(QuoteFilter{Status: "expired"})
	if len(exp) != 1 || exp[0].ID != old.ID {
		t.Fatalf("abgelaufen: %+v", exp)
	}
	if g, _ := st.Quote(old.ID); !g.Expired() {
		t.Error("Expired")
	}
	if g, _ := st.Quote(future.ID); g.Expired() {
		t.Error("nicht abgelaufen")
	}
	all, _ := st.Quotes(QuoteFilter{})
	open, _ := st.Quotes(QuoteFilter{Status: "open"})
	drafts, _ := st.Quotes(QuoteFilter{Status: "draft"})
	if len(all) != 3 || len(open) != 2 || len(drafts) != 1 || all[0].Status != "draft" {
		t.Errorf("Filter: %d %d %d", len(all), len(open), len(drafts))
	}
	// Angenommen bleibt angenommen, auch nach Ablauf
	st.SetQuoteStatus(old.ID, "accepted")
	if g, _ := st.Quote(old.ID); g.Expired() || g.DecidedAt == "" {
		t.Errorf("angenommen: %+v", g)
	}
}

func TestQuoteSettingsDefaults(t *testing.T) {
	st := openTest(t)
	st.db.Exec(`INSERT INTO settings(id, data) VALUES(1, '{"company_name":"Alt GmbH"}')`)
	set, _ := st.Settings()
	if set.QuotePrefix != "AN-{JJJJ}-" || set.QuoteDays != 30 || !strings.Contains(set.QuoteClosing, "{gueltig}") ||
		set.FormatQuoteNumber("2026", 7) != "AN-2026-0007" {
		t.Errorf("%+v", set)
	}
}
