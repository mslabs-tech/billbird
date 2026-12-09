package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"billbird/internal/bank"
)

// Alle Erwartungswerte von Hand gerechnet.

func finalized(t *testing.T, st *Store, issue string, items ...Item) *Invoice {
	t.Helper()
	inv := draft(t, st, issue, false, items...)
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	return fin
}

func pay(t *testing.T, st *Store, id int64, date string, amount int64) *Payment {
	t.Helper()
	p, err := st.AddPayment(id, date, amount, 0, "manual", "")
	if err != nil {
		t.Fatalf("Zahlung %d am %s: %v", amount, date, err)
	}
	return p
}

func isValidation(err error) bool {
	var ve ValidationError
	return errors.As(err, &ve)
}

// 100,00 netto + 19 % = 119,00 in zwei Teilen über den Jahreswechsel:
// 50,00 am 20.12.2026 → Steuer 50 × 19/119 = 7,983… → 7,98, netto 42,02;
// Rest 69,00 am 15.01.2027 → Steuer 19,00 − 7,98 = 11,02, netto 57,98.
func TestPartialPaymentsAcrossYears(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-12-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	p1 := pay(t, st, inv.ID, "2026-12-20", 5000)
	if p1.NetCents != 4202 || p1.TaxCents != 798 {
		t.Errorf("1. Zahlung: netto %d, Steuer %d", p1.NetCents, p1.TaxCents)
	}
	got, _ := st.Invoice(inv.ID)
	if got.Status != "open" || got.PaidAt != "" || got.PaidCents != 5000 || got.OpenCents() != 6900 || !got.PartlyPaid() {
		t.Errorf("nach Teilzahlung: %s %q bezahlt %d offen %d", got.Status, got.PaidAt, got.PaidCents, got.OpenCents())
	}
	p2 := pay(t, st, inv.ID, "2027-01-15", 6900)
	if p2.NetCents != 5798 || p2.TaxCents != 1102 {
		t.Errorf("2. Zahlung: netto %d, Steuer %d", p2.NetCents, p2.TaxCents)
	}
	got, _ = st.Invoice(inv.ID)
	if got.Status != "paid" || got.PaidAt != "2027-01-15" || got.OpenCents() != 0 || got.PartlyPaid() {
		t.Errorf("nach Restzahlung: %s %q offen %d", got.Status, got.PaidAt, got.OpenCents())
	}
	// EÜR: jede Zahlung in ihrem Jahr
	for _, c := range []struct {
		year       string
		net, ust   int64
		invoiceCnt int
	}{{"2026", 4202, 798, 1}, {"2027", 5798, 1102, 1}} {
		e, err := st.EUR(c.year)
		if err != nil {
			t.Fatal(err)
		}
		var net, ust int64
		for _, l := range e.Income {
			switch l.Key {
			case PosRevenue:
				net = l.Cents
			case "ust":
				ust = l.Cents
			}
		}
		if net != c.net || ust != c.ust || e.InvoiceCount != c.invoiceCnt {
			t.Errorf("EÜR %s: Erlöse %d, USt %d, Rechnungen %d", c.year, net, ust, e.InvoiceCount)
		}
	}
	// Auswertung und Kleinunternehmer-Umsatz nach Zahlungstag; der Gesamtumsatz (§ 19 UStG) ohne Umsatzsteuer
	flows, err := st.Flows("2026-01-01", "2026-12-31")
	if err != nil || len(flows) != 1 || flows[0].Cents != 4202 || flows[0].Date != "2026-12-20" {
		t.Errorf("Flows 2026: %v %+v", err, flows)
	}
	sb, err := st.SmallBusinessStatus(time.Date(2027, 3, 1, 12, 0, 0, 0, Loc))
	if err != nil || sb.Revenue != 5798 || sb.PrevRevenue != 4202 {
		t.Errorf("Umsatz: %v %+v", err, sb)
	}
}

// Kumulierte Rundung: 1,19 € (1,00 + 0,19) in Raten 0,01 / 0,59 / 0,59.
// Steuer bis 0,01: 0,16 Cent → 0; bis 0,60: 9,58 → 10 Cent; bis 1,19: 19 Cent.
func TestPartialPaymentRounding(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01", Item{Description: "Kleinkram", QtyMilli: 1000, PriceCents: 100, RateBP: 1900})
	want := [][2]int64{{1, 0}, {49, 10}, {50, 9}}
	var net, tax int64
	for k, amount := range []int64{1, 59, 59} {
		p := pay(t, st, inv.ID, "2026-03-1"+string(rune('0'+k)), amount)
		if p.NetCents != want[k][0] || p.TaxCents != want[k][1] {
			t.Errorf("Rate %d: netto %d, Steuer %d", k+1, p.NetCents, p.TaxCents)
		}
		net += p.NetCents
		tax += p.TaxCents
	}
	if net != 100 || tax != 19 {
		t.Errorf("Summe netto %d, Steuer %d", net, tax)
	}
}

// Mehrere Steuersätze: Aufteilung nach dem Gesamtverhältnis.
// 100,00 zu 19 % + 50,00 zu 7 % = 150,00 netto, 22,50 Steuer, 172,50 brutto.
// Zahlung 10,00: Steuer 10 × 22,50/172,50 = 1,3043… → 1,30.
func TestPartialPaymentMixedRates(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01",
		Item{Description: "A", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900},
		Item{Description: "B", QtyMilli: 1000, PriceCents: 5000, RateBP: 700})
	if inv.GrossCents != 17250 || inv.TaxCents != 2250 {
		t.Fatalf("Rechnung %d / %d", inv.GrossCents, inv.TaxCents)
	}
	p := pay(t, st, inv.ID, "2026-03-05", 1000)
	if p.NetCents != 870 || p.TaxCents != 130 {
		t.Errorf("netto %d, Steuer %d", p.NetCents, p.TaxCents)
	}
	p = pay(t, st, inv.ID, "2026-03-06", 16250)
	if p.NetCents != 14130 || p.TaxCents != 2120 {
		t.Errorf("Rest: netto %d, Steuer %d", p.NetCents, p.TaxCents)
	}
}

func TestPaymentValidation(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	for _, c := range []struct {
		name   string
		date   string
		amount int64
		source string
	}{
		{"zu viel", "2026-03-02", 11901, "manual"},
		{"negativ", "2026-03-02", -100, "manual"},
		{"null", "2026-03-02", 0, "manual"},
		{"Datum", "2026-02-30", 100, "manual"},
		{"Quelle", "2026-03-02", 100, "hacker"},
	} {
		if _, err := st.AddPayment(inv.ID, c.date, c.amount, 0, c.source, ""); !isValidation(err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	d := draft(t, st, "2026-03-01", false, Item{Description: "X", QtyMilli: 1000, PriceCents: 100, RateBP: 1900})
	if _, err := st.AddPayment(d.ID, "2026-03-02", 100, 0, "manual", ""); !isValidation(err) {
		t.Errorf("Entwurf: %v", err)
	}
	pay(t, st, inv.ID, "2026-03-02", 11900)
	if _, err := st.AddPayment(inv.ID, "2026-03-03", 1, 0, "manual", ""); !isValidation(err) {
		t.Errorf("bezahlte Rechnung: %v", err)
	}
	if ps, _ := st.Payments(inv.ID); len(ps) != 1 {
		t.Errorf("Zahlungen: %d", len(ps))
	}
}

// SetPaid: Rest als Zahlung; Datum ändern nur bei einer Zahlung; leeres Datum nimmt alles zurück.
func TestSetPaidWithPartials(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	pay(t, st, inv.ID, "2026-03-05", 2000)
	if err := st.SetPaid(inv.ID, "2026-03-10"); err != nil {
		t.Fatal(err)
	}
	ps, _ := st.Payments(inv.ID)
	if len(ps) != 2 || ps[1].AmountCents != 9900 || ps[1].PaidOn != "2026-03-10" {
		t.Fatalf("Zahlungen: %+v", ps)
	}
	if err := st.SetPaid(inv.ID, "2026-03-11"); !isValidation(err) {
		t.Errorf("Datum bei zwei Zahlungen geändert: %v", err)
	}
	if err := st.SetPaid(inv.ID, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Invoice(inv.ID)
	if ps, _ := st.Payments(inv.ID); len(ps) != 0 || got.Status != "open" || got.PaidAt != "" || got.PaidCents != 0 {
		t.Errorf("nach Zurücknehmen: %d Zahlungen, %s %q", len(ps), got.Status, got.PaidAt)
	}
	// eine Zahlung: Datum lässt sich ändern
	st.SetPaid(inv.ID, "2026-03-12")
	if err := st.SetPaid(inv.ID, "2026-03-13"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.Invoice(inv.ID)
	ps, _ = st.Payments(inv.ID)
	if got.PaidAt != "2026-03-13" || len(ps) != 1 || ps[0].PaidOn != "2026-03-13" || ps[0].AmountCents != 11900 {
		t.Errorf("Datum: %q %+v", got.PaidAt, ps)
	}
}

// Einzelne Zahlung zurücknehmen: Rechnung wieder offen, Bankbuchung wieder neu.
func TestDeletePaymentResetsBankTx(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	if _, _, err := st.ImportTransactions([]bank.Transaction{{BookingDate: "2026-03-05", AmountCents: 11900, Counterparty: "Kunde", Purpose: inv.Number, Key: "csv:test1"}}); err != nil {
		t.Fatal(err)
	}
	txs, _ := st.Transactions("new", 0, 10)
	if len(txs) != 1 {
		t.Fatalf("Buchungen: %d", len(txs))
	}
	if _, err := st.AddPayment(inv.ID, "2026-03-05", 11900, txs[0].ID, "bank", ""); err != nil {
		t.Fatal(err)
	}
	st.LinkTransaction(txs[0].ID, inv.ID, 0)
	if err := st.DeletePaymentsForTx(txs[0].ID); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Invoice(inv.ID)
	tx, _ := st.Transaction(txs[0].ID)
	if got.Status != "open" || got.PaidCents != 0 || tx.Status != "new" || tx.InvoiceID != 0 {
		t.Errorf("Rechnung %s %d, Buchung %s %d", got.Status, got.PaidCents, tx.Status, tx.InvoiceID)
	}
	p := pay(t, st, inv.ID, "2026-03-06", 1000)
	if id, err := st.DeletePayment(p.ID); err != nil || id != inv.ID {
		t.Errorf("DeletePayment: %d %v", id, err)
	}
	if _, err := st.DeletePayment(p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("zweimal gelöscht: %v", err)
	}
}

// Storno einer teilweise bezahlten Rechnung: Zu erstatten ist das Gezahlte. Erstattung
// 50,00 → Steuer −7,98, netto −42,02; die EÜR gleicht sich aus.
func TestCancelPartlyPaid(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	pay(t, st, inv.ID, "2026-03-05", 5000)
	sto, err := st.Cancel(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	sto, _ = st.Invoice(sto.ID)
	if sto.Status != "open" || sto.Target() != -5000 || sto.OpenCents() != -5000 || !sto.RefundPending() {
		t.Fatalf("Storno: %s Ziel %d offen %d", sto.Status, sto.Target(), sto.OpenCents())
	}
	if _, err := st.AddPayment(sto.ID, "2026-03-10", -5001, 0, "manual", ""); !isValidation(err) {
		t.Errorf("Erstattung über das Gezahlte hinaus: %v", err)
	}
	if _, err := st.AddPayment(sto.ID, "2026-03-04", -5000, 0, "manual", ""); !isValidation(err) {
		t.Errorf("Erstattung vor dem Zahlungseingang: %v", err)
	}
	if _, err := st.AddPayment(sto.ID, "2026-03-10", 5000, 0, "manual", ""); !isValidation(err) {
		t.Errorf("Erstattung mit positivem Betrag: %v", err)
	}
	ps, _ := st.Payments(inv.ID)
	if _, err := st.DeletePayment(ps[0].ID); !isValidation(err) {
		t.Errorf("Zahlung einer stornierten Rechnung gelöscht: %v", err)
	}
	r := pay(t, st, sto.ID, "2026-03-10", -5000)
	if r.NetCents != -4202 || r.TaxCents != -798 {
		t.Errorf("Erstattung: netto %d, Steuer %d", r.NetCents, r.TaxCents)
	}
	sto, _ = st.Invoice(sto.ID)
	if sto.Status != "paid" || sto.PaidAt != "2026-03-10" {
		t.Errorf("Storno nach Erstattung: %s %q", sto.Status, sto.PaidAt)
	}
	e, _ := st.EUR("2026")
	for _, l := range e.Income {
		if (l.Key == PosRevenue || l.Key == "ust") && l.Cents != 0 {
			t.Errorf("EÜR %s = %d, erwartet 0", l.Key, l.Cents)
		}
	}
	// Storno einer unbezahlten Rechnung: nichts zu erstatten
	inv2 := finalized(t, st, "2026-04-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	sto2, err := st.Cancel(inv2.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if sto2.Status != "paid" {
		t.Errorf("Storno unbezahlt: %s", sto2.Status)
	}
	if err := st.SetPaid(sto2.ID, "2026-04-05"); err == nil {
		t.Error("Erstattung ohne Zahlung möglich")
	}
}

// Rechnung, die schon bei Anlage bezahlt ist (z. B. aus Regel oder API): eine Zahlung über alles.
func TestFinalizePaidCreatesPayment(t *testing.T) {
	st := invoiceStore(t, false)
	inv := &Invoice{CustName: "Kunde", IssueDate: "2026-05-01", PaidAt: "2026-05-01", Source: "api",
		Items: []Item{{Description: "Abo", QtyMilli: 1000, PriceCents: 4990, RateBP: 1900}}}
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	ps, _ := st.Payments(fin.ID)
	// 49,90 + 19 % = 9,481 → 9,48; brutto 59,38
	if fin.Status != "paid" || len(ps) != 1 || ps[0].AmountCents != 5938 || ps[0].TaxCents != 948 || ps[0].Source != "api" {
		t.Errorf("%s %+v", fin.Status, ps)
	}
}

// Übersicht: offene Beträge abzüglich Teilzahlungen.
func TestStatsOpenAfterPartial(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	pay(t, st, inv.ID, "2026-03-05", 4000)
	s, err := st.Stats()
	if err != nil || s.OpenCount != 1 || s.OpenCents != 7900 {
		t.Errorf("%v %+v", err, s)
	}
	ex, _ := st.ExpectedIncome(time.Date(2026, 3, 2, 0, 0, 0, 0, Loc))
	if ex.Next30 != 7900 {
		t.Errorf("erwartet %+v", ex)
	}
}

// Migration: Bisher bezahlte Rechnungen erhalten genau eine Zahlung.
func TestPaymentsMigration(t *testing.T) {
	st := invoiceStore(t, false)
	inv := finalized(t, st, "2026-03-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	st.SetPaid(inv.ID, "2026-03-05")
	open := finalized(t, st, "2026-03-01", Item{Description: "offen", QtyMilli: 1000, PriceCents: 500, RateBP: 1900})
	// Zustand vor der Migration herstellen: Tabelle weg, Version zurück
	ver := migrationIndex(t, "CREATE TABLE invoice_payments")
	if _, err := st.db.Exec("DROP TABLE invoice_payments"); err != nil {
		t.Fatal(err)
	}
	// nur diese Migration erneut ausführen (spätere Tabellen bestehen schon)
	if _, err := st.db.Exec(migrations[ver]); err != nil {
		t.Fatal(err)
	}
	ps, _ := st.Payments(inv.ID)
	if len(ps) != 1 || ps[0].AmountCents != 11900 || ps[0].NetCents != 10000 || ps[0].TaxCents != 1900 || ps[0].PaidOn != "2026-03-05" || ps[0].Source != "migration" {
		t.Errorf("übernommen: %+v", ps)
	}
	if ps, _ := st.Payments(open.ID); len(ps) != 0 {
		t.Errorf("offene Rechnung mit Zahlung: %+v", ps)
	}
}

// migrationIndex liefert die Nummer der Migration, die s enthält (0-basiert).
func migrationIndex(t *testing.T, s string) int {
	t.Helper()
	for i, m := range migrations {
		if strings.Contains(m, s) {
			return i
		}
	}
	t.Fatalf("Migration mit %q nicht gefunden", s)
	return 0
}
