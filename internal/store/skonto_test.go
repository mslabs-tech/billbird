package store

import (
	"testing"
)

// Werte von Hand: 268,07 netto + 19 % (50,9333 → 50,93) = 319,00; 2 % Skonto = 6,38 → zu zahlen 312,62.
// Zahlung 312,62 anteilig: USt 312,62 × 50,93 / 319,00 = 49,9114 → 49,91, netto 262,71.
// Skonto 6,38: USt 50,93 − 49,91 = 1,02, netto 5,36 (Minderung nach § 17 UStG).
func skontoInvoice(t *testing.T, st *Store) *Invoice {
	t.Helper()
	inv := &Invoice{CustName: "Kunde GmbH", CustStreet: "Weg 1", CustZip: "54321", CustCity: "Köln", CustCountry: "DE",
		IssueDate: "2026-12-07", SkontoBP: 200, SkontoDays: 7,
		Items: []Item{{Description: "Beratung", QtyMilli: 1000, PriceCents: 26807, RateBP: 1900}}}
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	return fin
}

func TestSkontoTerms(t *testing.T) {
	st := invoiceStore(t, false)
	inv := skontoInvoice(t, st)
	if inv.GrossCents != 31900 || inv.SkontoDate() != "2026-12-14" || inv.DueDate != "2026-12-21" ||
		inv.SkontoCents() != 638 || inv.SkontoPayCents() != 31262 {
		t.Fatalf("Bedingung: %d %s %s %d", inv.GrossCents, inv.SkontoDate(), inv.DueDate, inv.SkontoCents())
	}
	// unveränderlich
	for _, q := range []string{"UPDATE invoices SET skonto_bp = 300 WHERE id = ?", "UPDATE invoices SET skonto_days = 30 WHERE id = ?"} {
		if _, err := st.db.Exec(q, inv.ID); err == nil {
			t.Errorf("erlaubt: %s", q)
		}
	}
	// Eingabeprüfung
	for name, f := range map[string]func(*Invoice){
		"nur Prozent":        func(i *Invoice) { i.SkontoDays = 0 },
		"nur Tage":           func(i *Invoice) { i.SkontoBP = 0 },
		"100 %":              func(i *Invoice) { i.SkontoBP = 10000 },
		"Frist > Fälligkeit": func(i *Invoice) { i.DueDate = "2026-12-10" },
		"Frist > 365":        func(i *Invoice) { i.SkontoDays = 366 },
	} {
		d := &Invoice{CustName: "K", IssueDate: "2026-12-07", SkontoBP: 200, SkontoDays: 7,
			Items: []Item{{Description: "x", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}}}
		f(d)
		if err := st.CreateDraft(d); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Frist länger als das Zahlungsziel aus den Einstellungen (14 Tage): Festschreiben lehnt ab
	long := &Invoice{CustName: "K", IssueDate: "2026-12-07", SkontoBP: 200, SkontoDays: 20,
		Items: []Item{{Description: "x", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}}}
	if err := st.CreateDraft(long); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Finalize(long.ID, fakeRender); !isValidation(err) {
		t.Errorf("Skontofrist nach Fälligkeit festgeschrieben: %v", err)
	}
	// schon bei Anlage bezahlt: kein Skonto auf dem Beleg
	paid := &Invoice{CustName: "K", IssueDate: "2026-12-07", PaidAt: "2026-12-07", SkontoBP: 200, SkontoDays: 7,
		Items: []Item{{Description: "x", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}}}
	st.CreateDraft(paid)
	if fin, err := st.Finalize(paid.ID, fakeRender); err != nil || fin.HasSkonto() {
		t.Errorf("bezahlt mit Skonto: %v %+v", err, fin)
	}
	if got, _ := st.Invoice(paid.ID); got.SkontoBP != 0 || got.SkontoDays != 0 {
		t.Errorf("gespeichert: %d %d", got.SkontoBP, got.SkontoDays)
	}
}

func TestApplySkonto(t *testing.T) {
	st := invoiceStore(t, false)
	inv := skontoInvoice(t, st)
	if _, err := st.ApplySkonto(inv.ID, ""); !isValidation(err) {
		t.Errorf("Skonto ohne Zahlung: %v", err)
	}
	// 312,60 gezahlt: Rest 6,40 > 6,38 + 1 Cent Toleranz → kein Skonto
	p, _ := st.AddPayment(inv.ID, "2026-12-12", 31260, 0, "manual", "")
	if got, _ := st.Invoice(inv.ID); got.SkontoFits() {
		t.Error("6,40 als Skonto akzeptiert")
	}
	if _, err := st.ApplySkonto(inv.ID, ""); !isValidation(err) {
		t.Errorf("zu viel Skonto: %v", err)
	}
	st.DeletePayment(p.ID)
	// 312,61: Rest 6,39 = 1 Cent Toleranz → passt
	p, _ = st.AddPayment(inv.ID, "2026-12-12", 31261, 0, "manual", "")
	if got, _ := st.Invoice(inv.ID); !got.SkontoFits() || !got.SkontoInTime("2026-12-12") || got.SkontoInTime("2026-12-15") {
		t.Error("Toleranz oder Frist")
	}
	st.DeletePayment(p.ID)

	// 312,62 am 12.12.: Skonto 6,38 abziehen
	pay, err := st.AddPayment(inv.ID, "2026-12-12", 31262, 0, "manual", "")
	if err != nil || pay.TaxCents != 4991 || pay.NetCents != 26271 {
		t.Fatalf("Zahlung: %v %+v", err, pay)
	}
	d, err := st.ApplySkonto(inv.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if d.AmountCents != 638 || d.NetCents != 536 || d.TaxCents != 102 || d.OnDate != "2026-12-12" {
		t.Errorf("Abzug: %+v", d)
	}
	got, _ := st.Invoice(inv.ID)
	if got.Status != "paid" || got.PaidAt != "2026-12-12" || got.SkontoTakenCents != 638 || got.OpenCents() != 0 || got.PaidCents != 31262 {
		t.Errorf("Rechnung: %s %s %d %d", got.Status, got.PaidAt, got.SkontoTakenCents, got.OpenCents())
	}
	if _, err := st.ApplySkonto(inv.ID, ""); !isValidation(err) {
		t.Errorf("doppelt: %v", err)
	}
	// EÜR: nur die Zahlung ist Einnahme (Zuflussprinzip), das Skonto nicht
	e, err := st.EUR("2026", false)
	if err != nil || e.IncomeTotal != 31262 {
		t.Errorf("EÜR: %v %d", err, e.IncomeTotal)
	}

	// zurücknehmen: wieder offen mit 6,38
	if err := st.RemoveSkonto(inv.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Invoice(inv.ID); got.Status != "open" || got.OpenCents() != 638 || got.SkontoTakenCents != 0 {
		t.Errorf("zurückgenommen: %+v", got)
	}
	if err := st.RemoveSkonto(inv.ID); !isValidation(err) {
		t.Errorf("zweimal zurückgenommen: %v", err)
	}
	// Zahlung zurücknehmen nimmt auch das Skonto zurück
	st.ApplySkonto(inv.ID, "")
	if _, err := st.DeletePayment(pay.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Invoice(inv.ID); got.Status != "open" || got.OpenCents() != 31900 || got.SkontoTakenCents != 0 {
		t.Errorf("nach Löschen der Zahlung: %+v", got)
	}
	if _, err := st.Deduction(inv.ID); err != ErrNotFound {
		t.Errorf("Abzug übrig: %v", err)
	}

	// Storno einer mit Skonto bezahlten Rechnung: erstattet wird, was gezahlt wurde
	st.AddPayment(inv.ID, "2026-12-12", 31262, 0, "manual", "")
	st.ApplySkonto(inv.ID, "")
	sto, err := st.Cancel(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	sto, _ = st.Invoice(sto.ID)
	if sto.HasSkonto() || sto.OpenCents() != -31262 {
		t.Errorf("Storno: Skonto %v, zu erstatten %d", sto.HasSkonto(), sto.OpenCents())
	}
}
