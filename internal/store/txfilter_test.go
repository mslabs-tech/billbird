package store

import (
	"testing"

	"billbird/internal/bank"
)

// Filter der Bankliste: Jahr, Zeitraum (einschließlich), Richtung, Suche; Summen über alle
// Treffer unabhängig von der Anzeigegrenze.
func TestTxFilterTotals(t *testing.T) {
	st := openTest(t)
	const iban = "DE44500105175407324931"
	in := []struct {
		date  string
		cents int64
		name  string
	}{
		{"2025-12-31", 2000, "Abo Kunde"},
		{"2026-01-01", 2000, "Abo Kunde"},
		{"2026-01-15", -1999, "Hosting AG"},
		{"2026-01-31", -1, "Bankgebühr"},
		{"2026-02-01", 12345, "Muster GmbH"},
	}
	var imp []bank.Transaction
	for _, x := range in {
		imp = append(imp, csvTx(x.date, x.cents, x.name, iban, "Zweck "+x.name))
	}
	bank.AssignKeys(imp, "")
	if _, _, err := st.ImportTransactions(imp); err != nil {
		t.Fatal(err)
	}
	check := func(name string, f TxFilter, count int, inC, outC int64) {
		t.Helper()
		tot, err := st.TxTotals(f)
		if err != nil || tot.Count != count || tot.InCents != inC || tot.OutCents != outC {
			t.Errorf("%s: %v %+v", name, err, tot)
		}
		f.Limit = -1
		if l, _ := st.FindTransactions(f); len(l) != count {
			t.Errorf("%s: Liste %d", name, len(l))
		}
	}
	check("alle", TxFilter{}, 5, 16345, -2000)
	check("Jahr 2026", TxFilter{Year: "2026"}, 4, 14345, -2000)
	check("Januar einschließlich Grenzen", TxFilter{From: "2026-01-01", To: "2026-01-31"}, 3, 2000, -2000)
	check("Jahreswechsel", TxFilter{From: "2025-12-31", To: "2026-01-01"}, 2, 4000, 0)
	check("Abbuchungen", TxFilter{Direction: "out"}, 2, 0, -2000)
	check("Suche Name", TxFilter{Q: "abo"}, 2, 4000, 0)
	check("Suche Betrag", TxFilter{Q: "19,99"}, 1, 0, -1999)
	check("Suche + Jahr", TxFilter{Q: "abo", Year: "2025"}, 1, 2000, 0)
	check("leer", TxFilter{Year: "2024"}, 0, 0, 0)
	// Anzeigegrenze schneidet die Liste, nicht die Summen
	if l, _ := st.FindTransactions(TxFilter{Limit: 2}); len(l) != 2 || l[0].BookingDate != "2026-02-01" {
		t.Errorf("Grenze: %+v", l)
	}
}
