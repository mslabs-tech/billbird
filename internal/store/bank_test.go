package store

import (
	"path/filepath"
	"testing"

	"billbird/internal/bank"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "erp.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func countTx(t *testing.T, st *Store) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM bank_transactions").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func csvTx(date string, cents int64, name, iban, purpose string) bank.Transaction {
	return bank.Transaction{BookingDate: date, ValueDate: date, AmountCents: cents, Currency: "EUR", Counterparty: name, IBAN: iban, Purpose: purpose}
}

// Keine Doppelungen: weder beim erneuten Import derselben Datei, noch bei
// überlappenden Exporten, noch zwischen CSV und automatischem Abruf.
func TestImportNoDuplicates(t *testing.T) {
	st := openTest(t)
	const ibanA = "DE02120300000000202051"
	file1 := []bank.Transaction{
		csvTx("2026-11-02", 11900, "Kunde A GmbH", ibanA, "RE-2026-0001"),
		csvTx("2026-11-03", -999, "Hosting AG", "DE89370400440532013000", "Rechnung 4711"),
		// zwei echte gleiche Zahlungen am selben Tag: beide behalten
		csvTx("2026-11-05", -500, "Parkhaus", "", "Parken"),
		csvTx("2026-11-05", -500, "Parkhaus", "", "Parken"),
	}
	bank.AssignKeys(file1, "")
	if a, d, err := st.ImportTransactions(file1); err != nil || a != 4 || d != 0 {
		t.Fatalf("erster Import: %d neu, %d doppelt, %v", a, d, err)
	}

	// dieselbe Datei nochmal
	again := append([]bank.Transaction(nil), file1...)
	for i := range again {
		again[i].Key = ""
	}
	bank.AssignKeys(again, "")
	if a, d, _ := st.ImportTransactions(again); a != 0 || d != 4 {
		t.Fatalf("erneuter Import: %d neu, %d doppelt", a, d)
	}

	// überlappender Export mit einer weiteren Buchung
	file2 := []bank.Transaction{
		csvTx("2026-11-05", -500, "Parkhaus", "", "Parken"),
		csvTx("2026-11-05", -500, "Parkhaus", "", "Parken"),
		csvTx("2026-11-20", 5000, "Kunde B", "DE75512108001245126199", "RE-2026-0002"),
	}
	bank.AssignKeys(file2, "")
	if a, d, _ := st.ImportTransactions(file2); a != 1 || d != 2 {
		t.Fatalf("überlappender Import: %d neu, %d doppelt", a, d)
	}

	// automatischer Abruf liefert dieselben Zahlungen mit anderem Text,
	// anderem Datum (+1 Tag) und eigenen Referenzen
	api := []bank.Transaction{
		{BookingDate: "2026-11-03", AmountCents: 11900, Counterparty: "KUNDE A GMBH", IBAN: ibanA, Purpose: "RE 2026 0001 Danke", Key: "eb:1"},
		{BookingDate: "2026-11-03", AmountCents: -999, Counterparty: "Hosting AG", IBAN: "DE89370400440532013000", Purpose: "Rg 4711 Kd 1", Key: "eb:2"},
		{BookingDate: "2026-11-05", AmountCents: -500, Counterparty: "PARKHAUS", Purpose: "Parken Karte", Key: "eb:3"},
		{BookingDate: "2026-11-05", AmountCents: -500, Counterparty: "PARKHAUS", Purpose: "Parken Karte", Key: "eb:4"},
		// am selben Tag ein drittes Mal geparkt – nach dem CSV-Export: neu
		{BookingDate: "2026-11-05", AmountCents: -500, Counterparty: "PARKHAUS", Purpose: "Parken Karte", Key: "eb:5"},
		{BookingDate: "2026-12-01", AmountCents: 2000, Counterparty: "Kunde C", Purpose: "Neu", Key: "eb:6"},
	}
	if a, d, _ := st.ImportTransactions(api); a != 2 || d != 4 {
		t.Fatalf("Abruf: %d neu, %d doppelt", a, d)
	}
	before := countTx(t, st)

	// erneuter Abruf (Überlappung) und erneuter CSV-Import: nichts Neues
	if a, _, _ := st.ImportTransactions(api); a != 0 {
		t.Fatalf("erneuter Abruf legte %d an", a)
	}
	if a, _, _ := st.ImportTransactions(again); a != 0 {
		t.Fatalf("CSV nach Abruf legte %d an", a)
	}
	// späterer CSV-Export enthält die per Abruf geholten Buchungen
	file3 := []bank.Transaction{
		csvTx("2026-11-05", -500, "Parkhaus", "", "Parken"),
		csvTx("2026-11-05", -500, "Parkhaus", "", "Parken"),
		csvTx("2026-11-05", -500, "Parkhaus", "", "Parken"),
		csvTx("2026-12-01", 2000, "Kunde C", "DE44500105175407324931", "Neu"),
	}
	bank.AssignKeys(file3, "")
	if a, _, _ := st.ImportTransactions(file3); a != 0 {
		t.Fatalf("späterer CSV-Export legte %d an", a)
	}
	if n := countTx(t, st); n != before || n != 7 {
		t.Fatalf("Buchungen: %d (vorher %d), erwartet 7", n, before)
	}
}
