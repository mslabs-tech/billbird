package store

import (
	"testing"
)

func fakeDunning(d *Dunning, inv *Invoice, seller Settings) ([]byte, error) {
	return []byte("%PDF " + d.Name() + " " + inv.Number), nil
}

// Rechnung 119,00 fällig am 15.03.2026 (Zahlungsziel 14 Tage ab 01.03.).
func dunningStore(t *testing.T) (*Store, *Invoice) {
	t.Helper()
	st := invoiceStore(t, false)
	set, _ := st.Settings()
	set.DunningFees = [4]int64{0, 0, 250, 500}
	set.DunningDays = 10
	set.DunningTexts[1] = "Rechnung {nummer} vom {datum}, fällig {faellig}: offen {offen}, Gebühren {gebuehr}, gesamt {gesamt} bis {frist} ({stufe}, {betrag})"
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	inv := finalized(t, st, "2026-03-01", Item{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	if inv.DueDate != "2026-03-15" {
		t.Fatalf("fällig %s", inv.DueDate)
	}
	return st, inv
}

func TestDunningLevelsAndFees(t *testing.T) {
	st, inv := dunningStore(t)
	if _, err := st.CreateDunning(inv.ID, 0, "2026-03-15", fakeDunning); !isValidation(err) {
		t.Errorf("am Fälligkeitstag gemahnt: %v", err)
	}
	pay(t, st, inv.ID, "2026-03-10", 1900) // Teilzahlung: offen 100,00

	// direkt die 1. Mahnung (Erinnerung übersprungen); Frist 10 Tage, über den Monatswechsel
	d1, err := st.CreateDunning(inv.ID, 1, "2026-03-25", fakeDunning)
	if err != nil {
		t.Fatal(err)
	}
	if d1.DueDate != "2026-04-04" || d1.OpenCents != 10000 || d1.FeeCents != 0 || d1.TotalCents() != 10000 {
		t.Errorf("1. Mahnung: %+v", d1)
	}
	want := "Rechnung RE-2026-0001 vom 01.03.2026, fällig 15.03.2026: offen 100,00 €, Gebühren 0,00 €, gesamt 100,00 € bis 04.04.2026 (1. Mahnung, 119,00 €)"
	if d1.Text != want {
		t.Errorf("Text:\n%s\nerwartet\n%s", d1.Text, want)
	}
	for _, c := range []struct {
		name  string
		level int
		date  string
	}{{"Erinnerung nach Mahnung", 0, "2026-04-10"}, {"gleiche Stufe", 1, "2026-04-10"}, {"Stufe 4", 4, "2026-04-10"},
		{"negativ", -1, "2026-04-10"}, {"vor letzter Mahnung", 2, "2026-03-24"}, {"Datum", 2, "2026-04-31"}} {
		if _, err := st.CreateDunning(inv.ID, c.level, c.date, fakeDunning); !isValidation(err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// 2. und 3. Mahnung: Gebühren laufen auf (2,50, dann 2,50 + 5,00)
	d2, err := st.CreateDunning(inv.ID, 2, "2026-04-10", fakeDunning)
	if err != nil || d2.FeeCents != 250 || d2.FeesBeforeCents != 0 || d2.TotalCents() != 10250 {
		t.Fatalf("2. Mahnung: %v %+v", err, d2)
	}
	d3, err := st.CreateDunning(inv.ID, 3, "2026-04-25", fakeDunning)
	if err != nil || d3.FeeCents != 500 || d3.FeesBeforeCents != 250 || d3.TotalCents() != 10750 || d3.DueDate != "2026-05-05" {
		t.Fatalf("3. Mahnung: %v %+v", err, d3)
	}
	ds, _ := st.Dunnings(inv.ID)
	if len(ds) != 3 || NextDunningLevel(ds) != -1 {
		t.Errorf("Mahnungen %d, nächste %d", len(ds), NextDunningLevel(ds))
	}
	if pdf, err := st.DunningPDF(d3.ID); err != nil || string(pdf) != "%PDF 3. Mahnung RE-2026-0001" {
		t.Errorf("PDF %q %v", pdf, err)
	}
	// Gebühren ändern nichts an der Rechnung: offen bleiben 100,00
	got, _ := st.Invoice(inv.ID)
	if got.OpenCents() != 10000 {
		t.Errorf("offen %d", got.OpenCents())
	}
}

// Nur offene, festgeschriebene Rechnungen lassen sich mahnen.
func TestDunningOnlyOpenInvoices(t *testing.T) {
	st, inv := dunningStore(t)
	d := draft(t, st, "2026-03-01", false, Item{Description: "X", QtyMilli: 1000, PriceCents: 100, RateBP: 1900})
	if _, err := st.CreateDunning(d.ID, 0, "2026-04-01", fakeDunning); !isValidation(err) {
		t.Errorf("Entwurf: %v", err)
	}
	paid := finalized(t, st, "2026-03-01", Item{Description: "Y", QtyMilli: 1000, PriceCents: 100, RateBP: 1900})
	st.SetPaid(paid.ID, "2026-03-20")
	if _, err := st.CreateDunning(paid.ID, 0, "2026-04-01", fakeDunning); !isValidation(err) {
		t.Errorf("bezahlt: %v", err)
	}
	sto, err := st.Cancel(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateDunning(inv.ID, 0, "2026-04-01", fakeDunning); !isValidation(err) {
		t.Errorf("storniert: %v", err)
	}
	if _, err := st.CreateDunning(sto.ID, 0, "2026-04-01", fakeDunning); !isValidation(err) {
		t.Errorf("Stornorechnung: %v", err)
	}
	if _, err := st.CreateDunning(9999, 0, "2026-04-01", fakeDunning); err != ErrNotFound {
		t.Errorf("unbekannt: %v", err)
	}
}

// GoBD: Mahnungen sind unveränderlich und nicht löschbar; nur der Versand wird vermerkt.
func TestDunningImmutable(t *testing.T) {
	st, inv := dunningStore(t)
	d, err := st.CreateDunning(inv.ID, 0, "2026-03-20", fakeDunning)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"UPDATE dunnings SET fee_cents = 1 WHERE id = ?",
		"UPDATE dunnings SET text = 'x' WHERE id = ?",
		"UPDATE dunnings SET pdf = x'00' WHERE id = ?",
		"UPDATE dunnings SET due_date = '2027-01-01' WHERE id = ?",
		"DELETE FROM dunnings WHERE id = ?",
	} {
		if _, err := st.db.Exec(q, d.ID); err == nil {
			t.Errorf("erlaubt: %s", q)
		}
	}
	if err := st.MarkDunningSent(d.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Dunning(d.ID); got.SentAt == "" || got.Text != d.Text {
		t.Errorf("%+v", got)
	}
}

// Übersicht: überfällig ab dem Tag nach der Fälligkeit; nächster Schritt erst nach Ablauf der Frist.
func TestOverdue(t *testing.T) {
	st, inv := dunningStore(t)
	notYet := finalized(t, st, "2026-03-10", Item{Description: "später fällig", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}) // fällig 24.03.
	if list, _ := st.Overdue("2026-03-15"); len(list) != 0 {
		t.Errorf("am Fälligkeitstag überfällig: %d", len(list))
	}
	list, err := st.Overdue("2026-03-20")
	if err != nil || len(list) != 1 || list[0].ID != inv.ID || list[0].DaysOverdue != 5 || list[0].NextLevel != 0 || !list[0].Due || list[0].Last != nil {
		t.Fatalf("%v %+v", err, list)
	}
	if _, err := st.CreateDunning(inv.ID, 0, "2026-03-20", fakeDunning); err != nil { // Frist bis 30.03.
		t.Fatal(err)
	}
	// über die Zeitumstellung (29.03.2026) hinweg: 15 Tage
	list, _ = st.Overdue("2026-03-30")
	if len(list) != 2 || list[0].ID != inv.ID || list[0].Due || list[0].NextLevel != 1 || list[0].Last.Level != 0 || list[0].DaysOverdue != 15 {
		t.Fatalf("Frist läuft: %+v", list[0])
	}
	if list[1].ID != notYet.ID || list[1].DaysOverdue != 6 {
		t.Errorf("zweite: %+v", list[1])
	}
	if list, _ := st.Overdue("2026-03-31"); !list[0].Due || list[0].NextName() != "1. Mahnung" {
		t.Errorf("nach Fristablauf: %+v", list[0])
	}
	// bezahlt → nicht mehr in der Liste
	st.SetPaid(inv.ID, "2026-03-31")
	if list, _ := st.Overdue("2026-04-01"); len(list) != 1 || list[0].ID != notYet.ID {
		t.Errorf("nach Zahlung: %+v", list)
	}
	if _, err := st.Overdue("31.03.2026"); !isValidation(err) {
		t.Errorf("Datumsformat: %v", err)
	}
}

// Ältere Einstellungen ohne Mahnwerte erhalten die Standardtexte und 7 Tage Frist.
func TestDunningSettingsDefaults(t *testing.T) {
	st := openTest(t)
	if _, err := st.db.Exec(`INSERT INTO settings(id, data) VALUES(1, '{"company_name":"Alt GmbH"}')`); err != nil {
		t.Fatal(err)
	}
	set, err := st.Settings()
	if err != nil || set.DunningDays != 7 || set.DunningTexts[3] != DefaultDunningTexts[3] || set.DunningSubject == "" || set.DunningFees != [4]int64{} {
		t.Errorf("%v %+v", err, set)
	}
}

// Mahnvorschläge: erst nach der Wartezeit ab Fälligkeit bzw. Fristende; nach der letzten Stufe keiner mehr;
// ältere Einstellungen ohne Wert erhalten 7 Tage.
func TestDunningSuggest(t *testing.T) {
	st, inv := dunningStore(t) // fällig 15.03.2026, Frist in Schreiben 10 Tage
	if set, _ := st.Settings(); set.DunningWaitDays != 7 {
		t.Fatalf("Vorgabe Wartezeit: %d", set.DunningWaitDays)
	}
	at := func(today string) OverdueItem {
		t.Helper()
		list, err := st.Overdue(today)
		if err != nil || len(list) != 1 {
			t.Fatalf("%s: %v %+v", today, err, list)
		}
		return list[0]
	}
	if o := at("2026-03-22"); !o.Due || o.Suggest || o.SuggestFrom != "2026-03-23" {
		t.Errorf("Wartezeit läuft: %+v", o)
	}
	if o := at("2026-03-23"); !o.Suggest || o.NextLevel != 0 {
		t.Errorf("ab 23.03. vorgeschlagen: %+v", o)
	}
	// Zahlungserinnerung am 23.03., Frist 02.04.; nächster Vorschlag ab 10.04.
	if _, err := st.CreateDunning(inv.ID, 0, "2026-03-23", fakeDunning); err != nil {
		t.Fatal(err)
	}
	if o := at("2026-04-03"); !o.Due || o.Suggest || o.SuggestFrom != "2026-04-10" {
		t.Errorf("nach Fristende, Wartezeit läuft: %+v", o)
	}
	if o := at("2026-04-10"); !o.Suggest || o.NextName() != "1. Mahnung" {
		t.Errorf("1. Mahnung vorgeschlagen: %+v", o)
	}
	// Wartezeit 0: am Tag nach Fristende
	set, _ := st.Settings()
	set.DunningWaitDays = 0
	st.SaveSettings(set)
	if o := at("2026-04-03"); !o.Suggest {
		t.Errorf("ohne Wartezeit: %+v", o)
	}
	// alle Stufen ausgeschöpft: kein Vorschlag mehr
	for _, d := range []struct {
		level int
		date  string
	}{{1, "2026-04-10"}, {2, "2026-04-25"}, {3, "2026-05-10"}} {
		if _, err := st.CreateDunning(inv.ID, d.level, d.date, fakeDunning); err != nil {
			t.Fatal(err)
		}
	}
	if o := at("2026-06-30"); o.Suggest || o.NextLevel != -1 {
		t.Errorf("nach 3. Mahnung: %+v", o)
	}
}
