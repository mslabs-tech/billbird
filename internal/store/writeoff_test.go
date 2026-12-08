package store

import "testing"

// Werte von Hand (Rechnung aus skontoInvoice: 268,07 netto + 50,93 USt = 319,00):
// Teilzahlung 100,00 am 07.12.2026: USt 100,00 × 50,93 / 319,00 = 15,9655 → 15,97, netto 84,03.
// Ausfall 219,00: USt 50,93 − 15,97 = 34,96, netto 184,04 (= 268,07 − 84,03).
func TestWriteOff(t *testing.T) {
	st := invoiceStore(t, false)
	inv := skontoInvoice(t, st)
	if _, err := st.AddPayment(inv.ID, "2026-12-07", 10000, 0, "manual", ""); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ date, note string }{
		"Zukunft":            {"2999-01-01", ""},
		"vor Rechnungsdatum": {"2026-12-06", ""},
		"ungültig":           {"7.12.2026", ""},
	} {
		if _, err := st.WriteOff(inv.ID, c.date, c.note); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	d, err := st.WriteOff(inv.ID, "2026-12-08", "Insolvenz")
	if err != nil {
		t.Fatal(err)
	}
	if d.AmountCents != 21900 || d.TaxCents != 3496 || d.NetCents != 18404 || d.Kind != "bad_debt" {
		t.Errorf("Ausfall: %+v", d)
	}
	got, _ := st.Invoice(inv.ID)
	if got.Status != "paid" || got.PaidAt != "2026-12-08" || got.WrittenOffCents != 21900 || got.OpenCents() != 0 ||
		!got.WrittenOff() || got.CanWriteOff() || got.SkontoTakenCents != 0 {
		t.Errorf("Rechnung: %s %s %d %d", got.Status, got.PaidAt, got.WrittenOffCents, got.OpenCents())
	}
	// keine Einnahme: in der EÜR zählt nur die Teilzahlung
	e, err := st.EUR("2026", false)
	if err != nil {
		t.Fatal(err)
	}
	if e.Income[0].Cents != 8403 {
		t.Errorf("EÜR Umsatz: %d, erwartet 8403 (nur die Teilzahlung netto)", e.Income[0].Cents)
	}
	// zweimal, Skonto zurücknehmen und Storno gehen nicht
	if _, err := st.WriteOff(inv.ID, "2026-12-08", ""); !isValidation(err) {
		t.Errorf("doppelt: %v", err)
	}
	if err := st.RemoveSkonto(inv.ID); !isValidation(err) {
		t.Errorf("Skonto statt Ausfall zurückgenommen: %v", err)
	}
	if _, err := st.Cancel(inv.ID, fakeRender); !isValidation(err) {
		t.Errorf("Storno einer ausgebuchten Rechnung: %v", err)
	}
	// zurücknehmen: wieder offen mit dem alten Rest, danach zahlt der Kunde doch
	if err := st.RemoveWriteOff(inv.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = st.Invoice(inv.ID)
	if got.Status != "open" || got.PaidAt != "" || got.WrittenOffCents != 0 || got.OpenCents() != 21900 {
		t.Errorf("zurückgenommen: %s %q %d %d", got.Status, got.PaidAt, got.WrittenOffCents, got.OpenCents())
	}
	if err := st.RemoveWriteOff(inv.ID); !isValidation(err) {
		t.Errorf("doppelt zurückgenommen: %v", err)
	}
	if _, err := st.AddPayment(inv.ID, "2026-12-08", 21900, 0, "manual", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.Invoice(inv.ID); got.Status != "paid" || got.WrittenOffCents != 0 {
		t.Errorf("nachträglich bezahlt: %s %d", got.Status, got.WrittenOffCents)
	}
}

// Ganz ohne Zahlung ausgebucht, als Kleinunternehmer (ohne Umsatzsteuer); die Tabelle kennt nur die erlaubten Arten.
func TestWriteOffWithoutPayment(t *testing.T) {
	st := invoiceStore(t, true) // Kleinunternehmer: keine Umsatzsteuer
	inv := &Invoice{CustName: "K", CustStreet: "Weg 1", CustZip: "54321", CustCity: "Köln", IssueDate: "2026-11-02", SmallBusiness: true,
		Items: []Item{{Description: "x", QtyMilli: 1000, PriceCents: 50000}}}
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	if _, err := st.WriteOff(inv.ID, "2026-12-01", ""); !isValidation(err) {
		t.Errorf("Entwurf ausgebucht: %v", err)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.WriteOff(fin.ID, "2026-12-01", "")
	if err != nil {
		t.Fatal(err)
	}
	if d.AmountCents != 50000 || d.NetCents != 50000 || d.TaxCents != 0 {
		t.Errorf("Ausfall: %+v", d)
	}
	// Spalten der Tabelle nach der Migration vollständig
	var n int
	st.db.QueryRow("SELECT COUNT(*) FROM invoice_deductions WHERE kind = 'bad_debt' AND note = '' AND created_at <> ''").Scan(&n)
	if n != 1 {
		t.Errorf("Abzüge: %d", n)
	}
	if _, err := st.db.Exec("INSERT INTO invoice_deductions(invoice_id, kind, on_date, amount_cents, net_cents, tax_cents, created_at) VALUES(?, 'other', '2026-12-01', 1, 1, 0, 'x')", fin.ID); err == nil {
		t.Error("unbekannte Art erlaubt")
	}
}
