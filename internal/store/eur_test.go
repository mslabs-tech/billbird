package store

import (
	"errors"
	"strings"
	"testing"
)

func receipt(t *testing.T, st *Store, kind, date, paid, cat string, gross, tax int64) *Receipt {
	t.Helper()
	r := &Receipt{Kind: kind, Date: date, PaidAt: paid, Supplier: "Lieferant " + cat, Category: cat, GrossCents: gross, TaxCents: tax, NetCents: gross - tax}
	if err := st.SaveReceipt(r); err != nil {
		t.Fatal(cat, err)
	}
	return r
}

func paidInvoice(t *testing.T, st *Store, small bool, issue, paid string, net, rate int64) *Invoice {
	t.Helper()
	inv := draft(t, st, issue, small, Item{Description: "Leistung", QtyMilli: 1000, PriceCents: net, RateBP: rate})
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if paid != "" {
		if err := st.SetPaid(fin.ID, paid); err != nil {
			t.Fatal(err)
		}
	}
	return fin
}

// Ein komplettes Jahr mit Regelbesteuerung, alle Werte von Hand gerechnet.
func TestEURRegular(t *testing.T) {
	st := invoiceStore(t, false)
	paidInvoice(t, st, false, "2026-02-20", "2026-03-01", 100000, 1900) // 1.000 + 190 USt
	paidInvoice(t, st, false, "2025-12-20", "2026-01-05", 50000, 700)   // Rechnung aus 2025, bezahlt 2026: zählt 2026
	paidInvoice(t, st, false, "2025-12-01", "2025-12-31", 20000, 1900)  // bezahlt 2025: zählt nicht
	paidInvoice(t, st, false, "2026-11-01", "", 70000, 1900)            // offen: zählt nicht
	paidInvoice(t, st, false, "2026-11-20", "2027-01-02", 30000, 1900)  // bezahlt 2027: zählt nicht

	receipt(t, st, "income", "2026-05-01", "2026-05-02", "einnahme_sonstige", 11900, 1900) // 100 + 19
	receipt(t, st, "expense", "2026-04-01", "2026-04-01", "software", 11900, 1900)         // 100 + 19
	receipt(t, st, "expense", "2026-06-01", "2026-06-01", "bewirtung", 11900, 1900)        // 70 abziehbar, 30 nicht
	receipt(t, st, "expense", "2026-07-01", "2026-07-01", "anlage", 238000, 38000)         // AfA gesondert, Vorsteuer sofort
	receipt(t, st, "expense", "2026-02-10", "2026-02-10", "ust_zahlung", 50000, 0)         // USt-Vorauszahlung
	receipt(t, st, "expense", "2026-08-01", "", "software", 5000, 798)                     // unbezahlt
	receipt(t, st, "expense", "2025-12-28", "2026-01-03", "software", 1190, 190)           // Beleg 2025, bezahlt 2026: zählt 2026
	receipt(t, st, "expense", "2026-12-28", "2027-01-03", "software", 1190, 190)           // bezahlt 2027: zählt nicht

	e, err := st.EUR("2026")
	if err != nil {
		t.Fatal(err)
	}
	line := func(ls []EURLine, key string) int64 {
		for _, l := range ls {
			if l.Key == key {
				return l.Cents
			}
		}
		return 0
	}
	// Einnahmen: 1.000 + 500 netto; USt 190 + 35 + 19 (sonstige Einnahme); sonstige 100
	if got := line(e.Income, PosRevenue); got != 150000 {
		t.Errorf("Erlöse %d", got)
	}
	if got := line(e.Income, "ust"); got != 24400 {
		t.Errorf("vereinnahmte USt %d", got)
	}
	if got := line(e.Income, "einnahme_sonstige"); got != 10000 {
		t.Errorf("sonstige Einnahmen %d", got)
	}
	// Ausgaben: Software 100 + 10; Bewirtung 70; USt-Zahlung 500; Vorsteuer 19 + 19 + 380 + 1,90
	if got := line(e.Expenses, "software"); got != 11000 {
		t.Errorf("Software %d", got)
	}
	if got := line(e.Expenses, "bewirtung"); got != 7000 {
		t.Errorf("Bewirtung %d", got)
	}
	if got := line(e.Expenses, "ust_zahlung"); got != 50000 {
		t.Errorf("USt-Zahlung %d", got)
	}
	if got := line(e.Expenses, "vorsteuer"); got != 41990 {
		t.Errorf("Vorsteuer %d", got)
	}
	if got := line(e.Expenses, "anlage"); got != 0 {
		t.Errorf("Anlagegut als Ausgabe gebucht: %d", got)
	}
	if e.IncomeTotal != 184400 || e.ExpenseTotal != 109990 || e.Profit != 74410 || e.NotDeductible != 3000 {
		t.Errorf("Summen: Einnahmen %d, Ausgaben %d, Gewinn %d, nicht abziehbar %d", e.IncomeTotal, e.ExpenseTotal, e.Profit, e.NotDeductible)
	}
	if len(e.AssetsMissing) != 1 || len(e.UnpaidReceipts) != 1 || e.InvoiceCount != 2 || e.UnpaidInvoices != 1 {
		t.Errorf("Prüfliste: Anlagen %d, unbezahlte Belege %d, Rechnungen %d, offen %d", len(e.AssetsMissing), len(e.UnpaidReceipts), e.InvoiceCount, e.UnpaidInvoices)
	}
	// Vorjahr und Folgejahr bekommen ihre Zahlungen
	e25, _ := st.EUR("2025")
	if line(e25.Income, PosRevenue) != 20000 || line(e25.Income, "ust") != 3800 {
		t.Errorf("2025: %+v", e25.Income)
	}
	e27, _ := st.EUR("2027")
	if line(e27.Income, PosRevenue) != 30000 || line(e27.Expenses, "software") != 1000 {
		t.Errorf("2027: %+v %+v", e27.Income, e27.Expenses)
	}
}

// Kleinunternehmer: alles brutto, keine USt- und Vorsteuerzeilen.
func TestEURSmallBusiness(t *testing.T) {
	st := invoiceStore(t, true)
	paidInvoice(t, st, true, "2026-03-01", "2026-03-05", 80000, 1900) // Steuersatz wird ignoriert
	receipt(t, st, "expense", "2026-04-01", "2026-04-01", "software", 11900, 1900)
	receipt(t, st, "expense", "2026-06-01", "2026-06-01", "bewirtung", 11900, 1900) // 70 % von 119 = 83,30
	e, err := st.EUR("2026")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range append(e.Income, e.Expenses...) {
		if l.Key == "ust" || l.Key == "vorsteuer" {
			t.Errorf("Kleinunternehmer mit %s-Zeile", l.Key)
		}
	}
	if e.IncomeTotal != 80000 || e.ExpenseTotal != 11900+8330 || e.NotDeductible != 3570 || e.Profit != 80000-20230 {
		t.Errorf("Einnahmen %d, Ausgaben %d, nicht abziehbar %d, Gewinn %d", e.IncomeTotal, e.ExpenseTotal, e.NotDeductible, e.Profit)
	}
}

// Kleinunternehmer: Erlöse aus Belegen (z. B. App-Store, Stripe) stehen in derselben Zeile wie bezahlte Rechnungen,
// eine zweite Erlöszeile gibt es nicht. Sonstige Einnahmen bleiben eigenständig.
// 800,00 + 50,00 − 10,00 (Erstattung) = 840,00 €, dazu 20,00 € sonstige Einnahmen.
func TestEURSmallBusinessRevenueReceipts(t *testing.T) {
	st := invoiceStore(t, true)
	paidInvoice(t, st, true, "2026-03-01", "2026-03-05", 80000, 1900)
	receipt(t, st, "income", "2026-04-01", "2026-04-01", PosRevenue, 5000, 0)
	receipt(t, st, "income", "2026-04-02", "2026-04-02", PosRevenue, -1000, 0)
	receipt(t, st, "income", "2026-05-01", "2026-05-01", "einnahme_sonstige", 2000, 0)
	e, err := st.EUR("2026")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Income) != 2 || e.Income[0].Key != posRevenueSmall || e.Income[0].Cents != 84000 || e.Income[0].Count != 3 ||
		e.Income[1].Key != "einnahme_sonstige" || e.Income[1].Cents != 2000 {
		t.Errorf("Einnahmen: %+v", e.Income)
	}
	if e.IncomeTotal != 86000 || e.Profit != 86000 {
		t.Errorf("Summe %d, Gewinn %d", e.IncomeTotal, e.Profit)
	}
}

// Wechsel im Jahr: Erlös-Belege zählen nach dem Status an ihrem Datum.
// Vorher 50,00 brutto; danach 119,00 = 100,00 netto + 19,00 USt.
func TestEURMixedYearRevenueReceipts(t *testing.T) {
	st := invoiceStore(t, true)
	if err := st.AddSmallBusinessChange("2025-09-15", false); err != nil {
		t.Fatal(err)
	}
	receipt(t, st, "income", "2025-04-01", "2025-04-01", PosRevenue, 5000, 0)
	receipt(t, st, "income", "2025-10-01", "2025-10-01", PosRevenue, 11900, 1900)
	e, err := st.EUR("2025")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Income) != 3 || e.Income[0].Key != posRevenueSmall || e.Income[0].Cents != 5000 ||
		e.Income[1].Key != PosRevenue || e.Income[1].Cents != 10000 || e.Income[1].Label != "Umsatzsteuerpflichtige Betriebseinnahmen (netto)" ||
		e.Income[2].Key != "ust" || e.Income[2].Cents != 1900 || e.IncomeTotal != 16900 {
		t.Errorf("Einnahmen: %+v, Summe %d", e.Income, e.IncomeTotal)
	}
}

// Die Prüfliste zählt nur Ausgaben ohne Datei, keine Einnahmen und keine Ausgaben mit Datei.
func TestEURReceiptsNoFile(t *testing.T) {
	st := invoiceStore(t, true)
	receipt(t, st, "income", "2026-04-01", "2026-04-01", PosRevenue, 5000, 0)
	receipt(t, st, "expense", "2026-04-02", "2026-04-02", "software", 1000, 0)
	with := receipt(t, st, "expense", "2026-04-03", "2026-04-03", "software", 2000, 0)
	if err := st.AddReceiptFile(with.ID, "rechnung.xml", "application/xml", []byte("<Invoice/>")); err != nil {
		t.Fatal(err)
	}
	e, err := st.EUR("2026")
	if err != nil {
		t.Fatal(err)
	}
	if e.ReceiptsNoFile != 1 || e.ReceiptCount != 3 {
		t.Errorf("ohne Datei %d, Belege %d", e.ReceiptsNoFile, e.ReceiptCount)
	}
}

// Storno einer bezahlten Rechnung: Die Erstattung mindert die Einnahmen erst im Jahr,
// in dem sie tatsächlich abfließt (§ 11 Abs. 2 EStG) – nicht am Tag des Stornos.
// Rechnung 100 + 19 = 119,00 €, bezahlt 2025; Storno Dezember 2025, erstattet Januar 2026.
func TestEURCancellation(t *testing.T) {
	st := invoiceStore(t, false)
	inv := paidInvoice(t, st, false, "2025-11-02", "2025-11-03", 10000, 1900)
	sto, err := st.Cancel(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	income := func(y string) (int64, int) {
		e, err := st.EUR(y)
		if err != nil {
			t.Fatal(err)
		}
		return e.IncomeTotal, e.OpenRefunds
	}
	// noch nicht erstattet: 2025 bleibt der Zufluss, Hinweis auf offene Erstattung
	if got, open := income("2025"); got != 11900 || open != 1 {
		t.Fatalf("vor Erstattung 2025: %d, offen %d", got, open)
	}
	// Erstattung vor dem Zahlungseingang ist unmöglich, ungültiges Datum auch
	var ve ValidationError
	if err := st.SetPaid(sto.ID, "2025-11-01"); !errors.As(err, &ve) {
		t.Errorf("Erstattung vor Zahlung: %v", err)
	}
	if err := st.SetPaid(sto.ID, "2026-02-30"); !errors.As(err, &ve) {
		t.Errorf("ungültiges Datum: %v", err)
	}
	if err := st.SetPaid(sto.ID, "2026-01-15"); err != nil {
		t.Fatal(err)
	}
	if got, open := income("2025"); got != 11900 || open != 0 {
		t.Errorf("2025 nach Erstattung: %d, offen %d", got, open)
	}
	if got, _ := income("2026"); got != -11900 {
		t.Errorf("2026: %d, erwartet -11900", got)
	}
	if s, _ := st.Invoice(sto.ID); s.Status != "paid" || s.RefundPending() {
		t.Errorf("Status nach Erstattung: %s", s.Status)
	}
	// Erstattung zurücknehmen: wieder offen, 2026 leer
	if err := st.SetPaid(sto.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := income("2026"); got != 0 {
		t.Errorf("2026 nach Zurücknehmen: %d", got)
	}
	// Offene Erstattungen sind keine offenen Forderungen
	if stats, _ := st.Stats(); stats.OpenCount != 0 || stats.OpenCents != 0 {
		t.Errorf("Stats: %d / %d", stats.OpenCount, stats.OpenCents)
	}
}

// Storno einer unbezahlten Rechnung: kein Geldfluss, nichts zu erstatten, EÜR unberührt.
func TestEURCancellationUnpaid(t *testing.T) {
	st := invoiceStore(t, false)
	inv := paidInvoice(t, st, false, "2026-03-01", "", 10000, 1900)
	sto, err := st.Cancel(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if sto.Status != "paid" || sto.PaidAt != "" || sto.RefundPending() {
		t.Errorf("Storno: status=%s paid=%q", sto.Status, sto.PaidAt)
	}
	var ve ValidationError
	if err := st.SetPaid(sto.ID, "2026-03-05"); !errors.As(err, &ve) {
		t.Errorf("Erstattung ohne Zahlung akzeptiert: %v", err)
	}
	e, _ := st.EUR("2026")
	if e.IncomeTotal != 0 || e.OpenRefunds != 0 || e.UnpaidInvoices != 0 {
		t.Errorf("EÜR: %d, offene Erstattungen %d, offene Rechnungen %d", e.IncomeTotal, e.OpenRefunds, e.UnpaidInvoices)
	}
}

// Wechsel von Kleinunternehmer zu Regelbesteuerung zum Jahreswechsel: Die EÜR des Vorjahres wird mit der
// aktuellen Einstellung gerechnet – das muss als Hinweis sichtbar sein, nicht still abweichen.
func TestEURModeMismatch(t *testing.T) {
	st := invoiceStore(t, true)
	paidInvoice(t, st, true, "2025-06-02", "2025-06-10", 50000, 1900)
	e, _ := st.EUR("2025")
	if e.ModeMismatch != 0 {
		t.Errorf("gleiche Einstellung: %d", e.ModeMismatch)
	}
	set, _ := st.Settings()
	set.SmallBusiness = false
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	paidInvoice(t, st, false, "2026-01-05", "2026-01-10", 10000, 1900)
	if e, _ := st.EUR("2025"); e.ModeMismatch != 1 {
		t.Errorf("2025 nach Wechsel: %d", e.ModeMismatch)
	}
	if e, _ := st.EUR("2026"); e.ModeMismatch != 0 {
		t.Errorf("2026: %d", e.ModeMismatch)
	}
	reg, err := st.AssetRegister("2025")
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Notes) != 1 || !strings.Contains(reg.Notes[0], "passen nicht zu den eingetragenen Kleinunternehmer-Zeiträumen") {
		t.Errorf("Anlageverzeichnis: %v", reg.Notes)
	}
}
