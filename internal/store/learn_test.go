package store

import (
	"testing"

	"billbird/internal/bank"
)

// book importiert eine Abbuchung und verbucht sie auf eine Kategorie (oder ignoriert sie).
func book(t *testing.T, st *Store, date string, cents int64, name, iban, purpose, category, note string) *BankTx {
	t.Helper()
	txs := []bank.Transaction{{BookingDate: date, AmountCents: cents, Counterparty: name, IBAN: iban, Purpose: purpose, Currency: "EUR"}}
	bank.AssignKeys(txs, "")
	if _, _, err := st.ImportTransactions(txs); err != nil {
		t.Fatal(err)
	}
	var id int64
	st.db.QueryRow("SELECT MAX(id) FROM bank_transactions").Scan(&id)
	tx, err := st.Transaction(id)
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case category != "":
		r := &Receipt{Kind: "expense", Date: date, Supplier: name, Description: purpose, Category: category,
			NetCents: -cents, GrossCents: -cents, PaidAt: date}
		if err := st.SaveReceipt(r); err != nil {
			t.Fatal(err)
		}
		if err := st.LinkTransactionReceipt(id, r.ID); err != nil {
			t.Fatal(err)
		}
	case note != "":
		st.SetTransactionStatus(id, "ignored", note)
	}
	return tx
}

func TestLearnCategories(t *testing.T) {
	st := openTest(t)
	hosting := &Category{Label: "Webhosting", Kind: "expense", PosKey: "software"}
	if err := st.SaveCategory(hosting); err != nil {
		t.Fatal(err)
	}
	domains := &Category{Label: "Domains", Kind: "expense", PosKey: "software"}
	if err := st.SaveCategory(domains); err != nil {
		t.Fatal(err)
	}
	const webhoster = "DE12500105170648489890"
	book(t, st, "2026-08-03", -999, "WEBHOSTER AG", webhoster, "Vertrag 4711 Hosting", hosting.Key, "")
	book(t, st, "2026-09-03", -999, "Webhoster AG", webhoster, "Vertrag 4711 Hosting", hosting.Key, "")
	book(t, st, "2026-09-15", -1200, "WEBHOSTER AG", webhoster, "Domain beispiel.example", domains.Key, "")
	book(t, st, "2026-07-01", -5000, "Max Muster", "DE89370400440532013000", "Umbuchung privat", "", "Privat")
	book(t, st, "2026-08-01", -5000, "Max Muster", "DE89370400440532013000", "Umbuchung privat", "", "Privat")
	book(t, st, "2026-08-10", -1990, "PayPal Europe S.a.r.l. et Cie S.C.A", "", "Adobe Creative Cloud Abo", "software", "")
	book(t, st, "2026-08-12", -2399, "PayPal Europe S.a.r.l. et Cie S.C.A", "", "Fachbuch Verlag Bestellung", "fortbildung", "")

	l, err := st.Learner()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		tx          BankTx
		action, cat string
		confident   bool
	}{
		{"Webhoster gleicher Betrag, anderer Text", BankTx{AmountCents: -999, Counterparty: "WEBHOSTER AG Berlin", Purpose: "Rechnung 10/2026"}, "receipt", hosting.Key, true},
		{"Webhoster über IBAN", BankTx{AmountCents: -999, Counterparty: "Unbekannt", IBAN: "DE12 5001 0517 0648 4898 90"}, "receipt", hosting.Key, true},
		{"Webhoster Domain-Betrag", BankTx{AmountCents: -1200, Counterparty: "Webhoster AG", IBAN: webhoster, Purpose: "Domain beispiel.example"}, "receipt", domains.Key, false},
		{"Privat ignorieren (nur Vorschlag)", BankTx{AmountCents: -5000, Counterparty: "Max Muster"}, "ignore", "", false},
		{"PayPal nach Verwendungszweck", BankTx{AmountCents: -1990, Counterparty: "PayPal Europe S.a.r.l. et Cie S.C.A", Purpose: "Adobe Creative Cloud"}, "receipt", "software", false},
		{"unbekannt", BankTx{AmountCents: -4200, Counterparty: "Neuer Laden"}, "", "", false},
		{"Eingang lernt nicht von Abbuchungen", BankTx{AmountCents: 999, Counterparty: "WEBHOSTER AG"}, "", "", false},
		{"Deutsche Bank ≠ Deutsche Telekom", BankTx{AmountCents: -999, Counterparty: "Deutsche Bank"}, "", "", false},
	}
	for _, c := range cases {
		sg := l.Suggest(&c.tx)
		if sg.Action != c.action || sg.Category != c.cat || sg.Confident != c.confident {
			t.Errorf("%s: %+v", c.name, sg)
		}
	}
	if sg := l.Suggest(&BankTx{AmountCents: -999, Counterparty: "WEBHOSTER AG"}); sg.Supplier != "Webhoster AG" || sg.Basis() == "" {
		t.Errorf("Lieferant aus jüngstem Beispiel erwartet: %+v", sg)
	}
	if got := st.SupplierCategory("Webhoster AG", "expense"); got != hosting.Key {
		t.Errorf("SupplierCategory: %q", got)
	}
}

func TestCategoryCRUD(t *testing.T) {
	st := openTest(t)
	c := &Category{Label: "  Webhosting  ", Kind: "expense", PosKey: "software"}
	if err := st.SaveCategory(c); err != nil || c.Key != "k_webhosting" || c.Label != "Webhosting" {
		t.Fatalf("%v %+v", err, c)
	}
	if err := st.SaveCategory(&Category{Label: "webhosting", Kind: "expense", PosKey: "software"}); err == nil {
		t.Error("doppelter Name erlaubt")
	}
	if err := st.SaveCategory(&Category{Label: "Falsch", Kind: "expense", PosKey: PosRevenue}); err == nil {
		t.Error("Einnahme-Position für Ausgabe erlaubt")
	}
	if err := st.SaveCategory(&Category{Label: "Webhosting", Kind: "income", PosKey: "einnahme_sonstige"}); err != nil {
		t.Errorf("gleicher Name bei anderer Art: %v", err)
	}
	if err := st.SaveReceipt(&Receipt{Kind: "expense", Date: "2026-01-02", Category: c.Key, NetCents: 100, GrossCents: 100}); err != nil {
		t.Fatal(err)
	}
	if archived, err := st.DeleteCategory(c.Key); err != nil || !archived {
		t.Errorf("benutzte Kategorie muss archiviert werden: %v %v", archived, err)
	}
	if err := st.SaveReceipt(&Receipt{Kind: "income", Date: "2026-01-02", Category: c.Key, NetCents: 100, GrossCents: 100}); err == nil {
		t.Error("Ausgabenkategorie für Einnahme erlaubt")
	}
	if st.RevenueCategory() != PosRevenue {
		t.Errorf("Standard-Erlöskategorie: %q", st.RevenueCategory())
	}
}
