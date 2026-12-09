package store

import (
	"strings"
	"testing"
)

// Angebot mit Kunde, ausgestellt.
func depositQuote(t *testing.T, st *Store, gross bool, discountBP int64, items ...Item) (*Quote, *Customer) {
	t.Helper()
	c := &Customer{Name: "Bauherr GmbH", Street: "Weg 1", Zip: "54321", City: "Köln", Country: "DE"}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	set, _ := st.Settings()
	q := &Quote{}
	q.ApplyCustomer(c)
	q.IssueDate, q.SmallBusiness, q.Subject, q.Items, q.PricesGross, q.DiscountBP = "2026-03-02", set.SmallBusiness, "Umbau Büro", items, gross, discountBP
	if err := st.SaveQuoteDraft(q); err != nil {
		t.Fatal(err)
	}
	if _, err := st.IssueQuote(q.ID, fakeQuotePDF); err != nil {
		t.Fatal(err)
	}
	q, _ = st.Quote(q.ID)
	return q, c
}

func finalizeDeposit(t *testing.T, st *Store, quoteID, pct int64, issue string) *Invoice {
	t.Helper()
	d, err := st.DepositFromQuote(quoteID, pct)
	if err != nil {
		t.Fatal(err)
	}
	d.IssueDate = issue
	if err := st.UpdateDraft(d); err != nil {
		t.Fatal(err)
	}
	out, err := st.Finalize(d.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type cents struct{ net, tax, gross int64 }

func totals(i *Invoice) cents { return cents{i.NetCents, i.TaxCents, i.GrossCents} }

// Zwei Abschläge (30 % und 20 %) auf ein Angebot mit 19 % und 7 %, dann die Schlussrechnung aus dem Angebot.
// Alle Beträge von Hand gerechnet.
func TestDepositsAndFinal(t *testing.T) {
	st := invoiceStore(t, false)
	q, cust := depositQuote(t, st, false, 0,
		Item{Description: "Trockenbau", QtyMilli: 1000, PriceCents: 1_000_000, RateBP: 1900},
		Item{Description: "Fachbuch", QtyMilli: 1000, PriceCents: 100_000, RateBP: 700})
	if q.NetCents != 1_100_000 || q.TaxCents != 197_000 {
		t.Fatalf("Angebot: %+v", totals(&q.Invoice))
	}
	d1 := finalizeDeposit(t, st, q.ID, 3000, "2026-03-10")
	// 30 %: 3.000,00 @19 % + 300,00 @7 % → USt 570,00 + 21,00
	if got := totals(d1); got != (cents{330_000, 59_100, 389_100}) || d1.DocType != "deposit" || d1.QuoteID != q.ID {
		t.Fatalf("Abschlag 1: %+v %s", got, d1.DocType)
	}
	if d1.ServiceFrom != "" {
		t.Errorf("Abschlag mit unterstelltem Leistungsdatum %s", d1.ServiceFrom)
	}
	if !strings.Contains(d1.Items[0].Description, "Abschlag 30 % auf Angebot") || !strings.Contains(d1.Items[0].Description, "Anteil 19 %") {
		t.Errorf("Text: %q", d1.Items[0].Description)
	}
	d2 := finalizeDeposit(t, st, q.ID, 2000, "2026-04-10")
	if got := totals(d2); got != (cents{220_000, 39_400, 259_400}) {
		t.Fatalf("Abschlag 2: %+v", got)
	}
	// Abschlag storniert, solange keine Schlussrechnung ihn abzieht: geht
	d3 := finalizeDeposit(t, st, q.ID, 1000, "2026-04-20")
	if _, err := st.Cancel(d3.ID, fakeRender); err != nil {
		t.Fatal(err)
	}
	if deps, _ := st.QuoteDeposits(q.ID); len(deps) != 2 {
		t.Errorf("Abschläge zum Angebot: %d", len(deps))
	}
	if av, _ := st.AvailableDeposits(cust.ID, 0); len(av) != 2 {
		t.Errorf("verfügbar: %d", len(av))
	}

	fin, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fin.DocType != "final" || len(fin.Items) != 6 || len(fin.Deposits) != 2 {
		t.Fatalf("Schlussrechnung: %s, %d Positionen, %d Abschläge", fin.DocType, len(fin.Items), len(fin.Deposits))
	}
	// Rest: 5.000,00 @19 % (USt 950,00) + 500,00 @7 % (USt 35,00)
	if got := totals(fin); got != (cents{550_000, 98_500, 648_500}) {
		t.Fatalf("Schlussrechnung: %+v", got)
	}
	if n, tx, g := fin.OverallTotals(); n != 1_100_000 || tx != 197_000 || g != 1_297_000 {
		t.Errorf("Gesamtleistung: %d %d %d", n, tx, g)
	}
	if it := fin.Items[2]; it.DepositID != d1.ID || it.PriceCents != -300_000 || it.RateBP != 1900 ||
		it.Description != "Abzüglich Abschlagsrechnung "+d1.Number+" vom 10.03.2026 (Anteil 19 % USt.)" {
		t.Errorf("Abzug: %+v", it)
	}
	// Speichern mit veränderten Abzugspositionen aus dem Formular: werden neu erzeugt
	fin.Items[2].PriceCents = -1
	fin.IssueDate = "2026-06-01"
	if err := st.UpdateDraft(fin); err != nil {
		t.Fatal(err)
	}
	if fin, err = st.Invoice(fin.ID); err != nil {
		t.Fatal(err)
	}
	if totals(fin) != (cents{550_000, 98_500, 648_500}) || len(fin.Items) != 6 {
		t.Errorf("nach Speichern: %+v, %d", totals(fin), len(fin.Items))
	}
	// Gesamtrabatt mit Abzügen nicht möglich
	fin.DiscountBP = 500
	if err := st.UpdateDraft(fin); err == nil || !strings.Contains(err.Error(), "Rabatt") {
		t.Errorf("Rabatt: %v", err)
	}
	fin.DiscountBP = 0
	// Abschlag nicht abziehbar, solange er Entwurf ist; aus anderem Kunden; storniert
	if _, err := st.DepositFromQuote(q.ID, 500); err == nil {
		t.Error("Abschlag auf berechnetes Angebot")
	}
	dr := &Invoice{DocType: "deposit", Items: []Item{{Description: "Abschlag", QtyMilli: 1000, PriceCents: 10_000, RateBP: 1900}}}
	dr.ApplyCustomer(cust)
	if err := st.CreateDraft(dr); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]int64{"Entwurf": dr.ID, "storniert": d3.ID} {
		f := *fin
		f.DepositIDs = append([]int64{}, d1.ID, id)
		if err := st.UpdateDraft(&f); err == nil {
			t.Errorf("%s abgezogen", name)
		}
	}
	other := &Customer{Name: "Andere AG", Street: "X 1", Zip: "1", City: "Y"}
	st.CreateCustomer(other)
	f := *fin
	f.CustomerID = other.ID
	if err := st.UpdateDraft(&f); err == nil || !strings.Contains(err.Error(), "anderen Kunden") {
		t.Errorf("fremder Kunde: %v", err)
	}
	// Abzüge höher als die Leistung
	f = *fin
	f.Items = []Item{{Description: "Rest", QtyMilli: 1000, PriceCents: 100_000, RateBP: 1900}}
	if err := st.UpdateDraft(&f); err == nil || !strings.Contains(err.Error(), "höher") {
		t.Errorf("negativ: %v", err)
	}
	st.DeleteDraft(dr.ID)

	fin, err = st.Finalize(fin.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if fin.Number == "" || totals(fin) != (cents{550_000, 98_500, 648_500}) {
		t.Fatalf("festgeschrieben: %+v", totals(fin))
	}
	// unveränderlich: Belegart und Abzüge
	if _, err := st.db.Exec("UPDATE invoices SET doc_type = '' WHERE id = ?", fin.ID); err == nil {
		t.Error("Belegart änderbar")
	}
	if _, err := st.db.Exec("UPDATE invoice_items SET deposit_id = NULL WHERE invoice_id = ?", fin.ID); err == nil {
		t.Error("Abzug änderbar")
	}
	// Abschlag schon abgezogen: weder stornierbar noch in einer zweiten Schlussrechnung
	if _, err := st.Cancel(d1.ID, fakeRender); err == nil || !strings.Contains(err.Error(), fin.Number) {
		t.Errorf("Storno des abgezogenen Abschlags: %v", err)
	}
	second := &Invoice{DocType: "final", DepositIDs: []int64{d2.ID}, Items: []Item{{Description: "X", QtyMilli: 1000, PriceCents: 900_000, RateBP: 1900}}}
	second.ApplyCustomer(cust)
	if err := st.CreateDraft(second); err == nil || !strings.Contains(err.Error(), "schon in der Schlussrechnung") {
		t.Errorf("doppelt abgezogen: %v", err)
	}
	if id, num := st.FinalOf(d2.ID); id != fin.ID || num != fin.Number {
		t.Errorf("FinalOf: %d %s", id, num)
	}
	if av, _ := st.AvailableDeposits(cust.ID, 0); len(av) != 0 {
		t.Errorf("noch verfügbar: %d", len(av))
	}
	// Storno der Schlussrechnung: Abzüge umgekehrt, Abschläge wieder frei
	sto, err := st.Cancel(fin.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if totals(sto) != (cents{-550_000, -98_500, -648_500}) || sto.DocType != "" || len(sto.DepositIDs) != 0 {
		t.Errorf("Storno: %+v %q %v", totals(sto), sto.DocType, sto.DepositIDs)
	}
	if av, _ := st.AvailableDeposits(cust.ID, 0); len(av) != 2 {
		t.Errorf("nach Storno verfügbar: %d", len(av))
	}
	if _, err := st.Cancel(d1.ID, fakeRender); err != nil {
		t.Errorf("Abschlag nach Storno der Schlussrechnung: %v", err)
	}
}

// Schlussrechnung mit Abschlag, der beim Festschreiben inzwischen in einer anderen Schlussrechnung steckt.
func TestFinalRaceAtFinalize(t *testing.T) {
	st := invoiceStore(t, false)
	q, cust := depositQuote(t, st, false, 0, Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 100_000, RateBP: 1900})
	d := finalizeDeposit(t, st, q.ID, 5000, "2026-03-10")
	mk := func() *Invoice {
		f := &Invoice{DocType: "final", DepositIDs: []int64{d.ID}, Items: []Item{{Description: "Leistung", QtyMilli: 1000, PriceCents: 100_000, RateBP: 1900}}}
		f.ApplyCustomer(cust)
		if err := st.CreateDraft(f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	a, b := mk(), mk()
	if _, err := st.Finalize(a.ID, fakeRender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Finalize(b.ID, fakeRender); err == nil || !strings.Contains(err.Error(), "schon in der Schlussrechnung") {
		t.Errorf("zweite Schlussrechnung: %v", err)
	}
}

// Rundung: 33,33 % von 333,33 € netto.
func TestDepositRounding(t *testing.T) {
	st := invoiceStore(t, false)
	q, _ := depositQuote(t, st, false, 0, Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 33_333, RateBP: 1900})
	d := finalizeDeposit(t, st, q.ID, 3333, "2026-03-10")
	// 33.333 × 33,33 % = 11.109,89 → 11.110; USt 19 % = 2.110,9 → 2.111
	if totals(d) != (cents{11_110, 2_111, 13_221}) {
		t.Fatalf("Abschlag: %+v", totals(d))
	}
	fin, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 33.333 − 11.110 = 22.223; USt 4.222,37 → 4.222
	if totals(fin) != (cents{22_223, 4_222, 26_445}) {
		t.Fatalf("Schluss: %+v", totals(fin))
	}
	if n, tx, g := fin.OverallTotals(); n != 33_333 || tx != 6_333 || g != 39_666 {
		t.Errorf("gesamt: %d %d %d", n, tx, g)
	}
}

// Bruttopreise und Gesamtrabatt im Angebot.
func TestDepositGrossAndDiscount(t *testing.T) {
	st := invoiceStore(t, false)
	q, _ := depositQuote(t, st, true, 1000, Item{Description: "Paket", QtyMilli: 1000, PriceCents: 11_900, RateBP: 1900})
	// Angebot: 119,00 brutto − 10 % = 107,10 brutto; USt 17,10; netto 90,00
	if totals(&q.Invoice) != (cents{9_000, 1_710, 10_710}) {
		t.Fatalf("Angebot: %+v", totals(&q.Invoice))
	}
	d := finalizeDeposit(t, st, q.ID, 5000, "2026-03-10")
	// 50 % von 107,10 brutto = 53,55; USt 53,55 × 19/119 = 8,55; netto 45,00
	if totals(d) != (cents{4_500, 855, 5_355}) || !d.PricesGross {
		t.Fatalf("Abschlag: %+v", totals(d))
	}
	fin, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Gesamtrabatt als Positionsrabatt: 119,00 − 10 % = 107,10; − 53,55 = 53,55 brutto; USt 8,55
	if fin.DiscountBP != 0 || fin.Items[0].DiscountBP != 1000 || totals(fin) != (cents{4_500, 855, 5_355}) {
		t.Fatalf("Schluss: %+v rabatt %d/%d", totals(fin), fin.DiscountBP, fin.Items[0].DiscountBP)
	}
}

// Kleinunternehmer: Abschlag und Schlussrechnung ohne Umsatzsteuer.
func TestDepositSmallBusiness(t *testing.T) {
	st := invoiceStore(t, true)
	q, _ := depositQuote(t, st, false, 0, Item{Description: "Gestaltung", QtyMilli: 2000, PriceCents: 45_000})
	d := finalizeDeposit(t, st, q.ID, 4000, "2026-03-10")
	if totals(d) != (cents{36_000, 0, 36_000}) {
		t.Fatalf("Abschlag: %+v", totals(d))
	}
	fin, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if totals(fin) != (cents{54_000, 0, 54_000}) || len(fin.Items) != 2 || fin.Items[1].RateBP != 0 {
		t.Fatalf("Schluss: %+v", totals(fin))
	}
	if _, err := st.DepositFromQuote(q.ID, 1000); err == nil {
		t.Error("Abschlag auf berechnetes Angebot")
	}
	for _, pct := range []int64{0, 10000, -5} {
		if _, err := st.DepositFromQuote(q.ID, pct); err == nil {
			t.Errorf("Prozentsatz %d angenommen", pct)
		}
	}
	// Abschläge nur in Schlussrechnungen
	inv := &Invoice{DepositIDs: []int64{d.ID}, CustName: "X", Items: []Item{{Description: "X", QtyMilli: 1000, PriceCents: 1}}}
	if err := st.CreateDraft(inv); err == nil {
		t.Error("Abzug in normaler Rechnung")
	}
}

// Abschläge 60 % + 40 % decken die ganze Leistung ab: Die Schlussrechnung lautet auf 0,00 € und ist damit
// erledigt – nicht offen, nicht überfällig, nicht zu mahnen. Der Beleg selbst trägt keinen Zahlungsvermerk.
func TestFinalZeroIsSettled(t *testing.T) {
	st := invoiceStore(t, false)
	q, _ := depositQuote(t, st, false, 0, Item{Description: "Montage", QtyMilli: 1000, PriceCents: 100_000, RateBP: 1900})
	d1 := finalizeDeposit(t, st, q.ID, 6000, "2026-03-10") // 600,00 + 114,00
	d2 := finalizeDeposit(t, st, q.ID, 4000, "2026-04-10") // 400,00 + 76,00
	if totals(d1) != (cents{60_000, 11_400, 71_400}) || totals(d2) != (cents{40_000, 7_600, 47_600}) {
		t.Fatalf("Abschläge: %+v %+v", totals(d1), totals(d2))
	}
	fin, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	fin.IssueDate = "2026-05-04"
	if err := st.UpdateDraft(fin); err != nil {
		t.Fatal(err)
	}
	var paidWhileRendering string
	render := func(inv *Invoice, s Settings) ([]byte, []byte, error) {
		paidWhileRendering = inv.PaidAt
		return fakeRender(inv, s)
	}
	fin, err = st.Finalize(fin.ID, render)
	if err != nil {
		t.Fatal(err)
	}
	if totals(fin) != (cents{0, 0, 0}) {
		t.Fatalf("Schlussrechnung: %+v", totals(fin))
	}
	if paidWhileRendering != "" {
		t.Errorf("Beleg mit Zahlungsvermerk %q gerendert", paidWhileRendering)
	}
	got, _ := st.Invoice(fin.ID)
	if got.Status != "paid" || got.PaidAt != "2026-05-04" || got.PaidCents != 0 || got.OpenCents() != 0 || got.Overdue() {
		t.Errorf("Status %s, bezahlt %q, Zahlungen %d, offen %d", got.Status, got.PaidAt, got.PaidCents, got.OpenCents())
	}
	if ps, _ := st.Payments(fin.ID); len(ps) != 0 {
		t.Errorf("Zahlungen: %+v", ps)
	}
	if od, _ := st.Overdue("2027-01-01"); len(od) != 2 { // nur die beiden unbezahlten Abschläge
		t.Errorf("überfällig: %d", len(od))
	}
	if err := st.SetPaid(fin.ID, "2026-05-05"); err == nil || !strings.Contains(err.Error(), "nichts zu zahlen") {
		t.Errorf("Datum ändern: %v", err)
	}
	e, _ := st.EUR("2026")
	if e.IncomeTotal != 0 || e.InvoiceCount != 0 {
		t.Errorf("EÜR: %d aus %d Rechnungen", e.IncomeTotal, e.InvoiceCount)
	}

	// Altbestand: vor der Korrektur offen festgeschrieben → die Migration erledigt sie
	if _, err := st.db.Exec("UPDATE invoices SET status = 'open', paid_at = NULL WHERE id = ?", fin.ID); err != nil {
		t.Fatal(err)
	}
	var zeroMigration string
	for _, m := range migrations {
		if strings.Contains(m, "Festgeschriebene Rechnungen über 0 €") {
			zeroMigration = m
		}
	}
	if _, err := st.db.Exec(zeroMigration); zeroMigration == "" || err != nil {
		t.Fatal("Migration für 0-€-Rechnungen:", err)
	}
	for _, id := range []int64{fin.ID, d1.ID, d2.ID} {
		got, _ := st.Invoice(id)
		want := "open"
		if id == fin.ID {
			want = "paid"
		}
		if got.Status != want {
			t.Errorf("nach Migration %s: %s", got.Number, got.Status)
		}
	}
	if got, _ := st.Invoice(fin.ID); got.PaidAt != "2026-05-04" {
		t.Errorf("Migration: bezahlt am %q", got.PaidAt)
	}
}
