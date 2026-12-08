package store

import (
	"strings"
	"testing"

	"billbird/internal/bank"
	"billbird/internal/gobd"
)

func table(t *testing.T, ds *gobd.DataSet, name string) gobd.Table {
	t.Helper()
	for _, tb := range ds.Tables {
		if tb.Name == name {
			return tb
		}
	}
	t.Fatalf("Tabelle %s fehlt", name)
	return gobd.Table{}
}

// Abgrenzung nach Jahr: Rechnung 2025, bezahlt 2026 → in 2025 (Rechnungsdatum) und 2026 (Zahlung); Entwürfe nie.
func TestGoBDExport(t *testing.T) {
	st := invoiceStore(t, false)
	if _, err := st.GoBDExport("26"); !isValidation(err) {
		t.Errorf("Jahr: %v", err)
	}
	// 100,00 + 19 % = 119,00, Rechnung vom 15.12.2025, bezahlt 05.01.2026
	old := paidInvoice(t, st, false, "2025-12-15", "2026-01-05", 10000, 1900)
	// 2026: 50,00 + 7 % = 53,50, offen; ein Entwurf
	cur := paidInvoice(t, st, false, "2026-03-02", "", 5000, 700)
	draft(t, st, "2026-04-01", false, Item{Description: "Entwurf", QtyMilli: 1000, PriceCents: 100, RateBP: 1900})
	// Forderungsausfall auf die offene Rechnung (2026)
	if _, err := st.WriteOff(cur.ID, "2026-06-30", "Insolvenz"); err != nil {
		t.Fatal(err)
	}
	receipt(t, st, "expense", "2025-12-28", "2026-01-03", "buero", 11900, 1900)
	receipt(t, st, "expense", "2024-05-01", "2024-05-01", "buero", 500, 0)
	if _, _, err := st.ImportTransactions([]bank.Transaction{
		{BookingDate: "2026-01-05", AmountCents: 11900, Counterparty: "Kunde \"A\"; GmbH", Purpose: "RE\nZeile 2", Key: "t1"},
		{BookingDate: "2025-12-30", AmountCents: -500, Counterparty: "B", Key: "t2"},
	}); err != nil {
		t.Fatal(err)
	}

	ds, err := st.GoBDExport("2026")
	if err != nil {
		t.Fatal(err)
	}
	if ds.Supplier != "Test GmbH" || ds.From != "2026-01-01" || ds.To != "2026-12-31" || !strings.Contains(ds.Comment, "2026") {
		t.Errorf("Kopf: %+v", ds)
	}
	inv := table(t, ds, "Rechnungen")
	if len(inv.Rows) != 2 {
		t.Fatalf("Rechnungen 2026: %v", inv.Rows)
	}
	// Spalten: ID, Nummer, Art, Status, Datum, von, bis, fällig, KdNr, Kunde, Land, USt-Id, KU, brutto?, Netto, USt, Brutto, Währung, Storno zu, erledigt am, Kategorie, Befreiung, festgeschrieben
	r := inv.Rows[0]
	if r[1] != old.Number || r[2] != "Rechnung" || r[3] != "erledigt" || r[4] != "15.12.2025" || r[14] != "100,00" || r[15] != "19,00" ||
		r[16] != "119,00" || r[19] != "05.01.2026" || r[12] != "nein" || r[17] != "EUR" {
		t.Errorf("Rechnung 2025: %v", r)
	}
	if r := inv.Rows[1]; r[1] != cur.Number || r[14] != "50,00" || r[15] != "3,50" || r[16] != "53,50" || r[19] != "30.06.2026" {
		t.Errorf("Rechnung 2026: %v", r)
	}
	if p := table(t, ds, "Zahlungen").Rows; len(p) != 1 || p[0][1] != fmtID(old.ID) || p[0][2] != "05.01.2026" || p[0][3] != "119,00" || p[0][4] != "100,00" || p[0][5] != "19,00" {
		t.Errorf("Zahlungen: %v", p)
	}
	if d := table(t, ds, "Abzuege").Rows; len(d) != 1 || d[0][2] != "Forderungsausfall" || d[0][4] != "53,50" || d[0][5] != "50,00" || d[0][6] != "3,50" || d[0][7] != "Insolvenz" {
		t.Errorf("Abzüge: %v", d)
	}
	if it := table(t, ds, "Rechnungspositionen").Rows; len(it) != 2 || it[0][3] != "1,000" || it[0][5] != "100,00" || it[0][6] != "19,00" || it[1][6] != "7,00" {
		t.Errorf("Positionen: %v", it)
	}
	// Beleg vom 28.12.2025, bezahlt 2026: im Export 2026; Beleg 2024 nicht
	if b := table(t, ds, "Belege").Rows; len(b) != 1 || b[0][3] != "28.12.2025" || b[0][13] != "03.01.2026" || b[0][11] != "119,00" || b[0][10] != "19,00" || b[0][2] != "Ausgabe" {
		t.Errorf("Belege: %v", b)
	}
	if b := table(t, ds, "Bankumsaetze").Rows; len(b) != 1 || b[0][3] != "119,00" || b[0][5] != `Kunde "A"; GmbH` {
		t.Errorf("Bank: %v", b)
	}
	if len(table(t, ds, "Kategorien").Rows) == 0 {
		t.Error("Kategorien fehlen")
	}

	// 2025: nur die Rechnung vom Dezember (noch ohne Zahlung im Jahr), Bankumsatz vom 30.12., Beleg vom 28.12.
	ds, err = st.GoBDExport("2025")
	if err != nil {
		t.Fatal(err)
	}
	if inv := table(t, ds, "Rechnungen").Rows; len(inv) != 1 || inv[0][1] != old.Number {
		t.Errorf("Rechnungen 2025: %v", inv)
	}
	if p := table(t, ds, "Zahlungen").Rows; len(p) != 0 {
		t.Errorf("Zahlungen 2025: %v", p)
	}
	if b := table(t, ds, "Bankumsaetze").Rows; len(b) != 1 || b[0][3] != "-5,00" {
		t.Errorf("Bank 2025: %v", b)
	}
	// leeres Jahr: Tabellen vorhanden, aber ohne Zeilen
	ds, err = st.GoBDExport("2030")
	if err != nil || len(table(t, ds, "Rechnungen").Rows) != 0 || len(ds.Tables) != 9 {
		t.Errorf("leeres Jahr: %v", err)
	}
}

// Stornorechnung: eigene Zeile mit Verweis auf die stornierte Rechnung und negativen Beträgen.
func TestGoBDExportCancellation(t *testing.T) {
	st := invoiceStore(t, false)
	orig := paidInvoice(t, st, false, "2026-02-01", "", 10000, 1900)
	storno, err := st.Cancel(orig.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := st.GoBDExport(storno.IssueDate[:4])
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, r := range table(t, ds, "Rechnungen").Rows {
		if r[1] == storno.Number {
			found = true
			if r[2] != "Stornorechnung" || r[18] != orig.Number || r[16] != "-119,00" || r[15] != "-19,00" {
				t.Errorf("Storno: %v", r)
			}
		}
		if r[1] == orig.Number && r[3] != "storniert" {
			t.Errorf("Original: %v", r)
		}
	}
	if !found {
		t.Error("Stornorechnung fehlt")
	}
}

func fmtID(v int64) string { return gobd.Fixed(v, 0) }
