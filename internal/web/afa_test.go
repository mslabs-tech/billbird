package web

import (
	"io"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

// Anlagegut über das Formular: Abschreibungsangaben, Plan am Beleg, Anlageverzeichnis, EÜR.
func TestFlowAssets(t *testing.T) {
	st, c := setup(t)
	login(t, c)

	// 2.380 € brutto, 19 % → 2.000 € netto; 3 Jahre ab 15.07.2026
	form := url.Values{"kind": {"expense"}, "date": {"2026-07-15"}, "supplier": {"Möbelhaus"}, "description": {"Schreibtisch"},
		"category": {"anlage"}, "gross": {"2380,00"}, "rate": {"19"}, "paid_at": {"2026-07-20"},
		"asset_method": {"linear"}, "asset_life_years": {"3"}}
	c.get("/receipts/new")
	if code, body, _ := c.post("/receipts", form); code != 200 || !strings.Contains(body, "Abschreibungsplan") {
		t.Fatalf("Beleg: %d", code)
	}
	rc, err := st.Receipt(1)
	if err != nil || rc.AssetMethod != "linear" || rc.AssetLifeYears != 3 || rc.NetCents != 200000 {
		t.Fatalf("%v %+v", err, rc)
	}
	_, body := c.get("/receipts/1")
	for _, want := range []string{"333,33 €", "1.666,67 €", "Buchwert 31.12."} {
		if !strings.Contains(body, want) {
			t.Errorf("Abschreibungsplan ohne %q", want)
		}
	}

	// ungültige Nutzungsdauer wird abgelehnt, nichts geändert
	bad := url.Values{}
	for k, v := range form {
		bad[k] = v
	}
	bad.Set("asset_life_years", "drei")
	c.get("/receipts/1")
	if code, body, _ := c.post("/receipts/1", bad); code != 200 || !strings.Contains(body, "Nutzungsdauer") {
		t.Errorf("ungültige Nutzungsdauer: %d", code)
	}
	if rc, _ := st.Receipt(1); rc.AssetLifeYears != 3 {
		t.Errorf("Nutzungsdauer geändert: %d", rc.AssetLifeYears)
	}

	// Abgang 10.03.2027 → 2027: AfA 166,67, Restbuchwert 1.500,00
	form.Set("disposed_on", "2027-03-10")
	c.get("/receipts/1")
	c.post("/receipts/1", form)
	_, body = c.get("/reports/anlagen?jahr=2027")
	for _, want := range []string{"Schreibtisch", "166,67 €", "1.500,00 €", "10.03.2027"} {
		if !strings.Contains(body, want) {
			t.Errorf("Anlageverzeichnis 2027 ohne %q", want)
		}
	}
	resp, err := c.c.Get(c.base + "/reports/anlagen.csv?jahr=2026")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := new(strings.Builder)
	if _, err := io.Copy(buf, resp.Body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "B-2026-0001;Schreibtisch;Möbelhaus;2026-07-15;2.000,00;linear;3;0,00;2.000,00;333,33;2027-03-10;0,00;1.666,67") {
		t.Errorf("CSV:\n%s", buf.String())
	}

	// EÜR 2026: AfA statt Ausgabe, Link zum Verzeichnis
	_, body = c.get("/reports/euer?jahr=2026")
	if !strings.Contains(body, "Absetzung für Abnutzung") || !strings.Contains(body, "333,33 €") || !strings.Contains(body, "/reports/anlagen?jahr=2026") {
		t.Errorf("EÜR ohne AfA")
	}
	e, _ := st.EUR("2026")
	if e.ExpenseTotal != 33333+38000 {
		t.Errorf("Ausgaben 2026: %d", e.ExpenseTotal)
	}

	// Anlagegut ohne Nutzungsdauer erscheint in der Prüfliste
	c.get("/receipts/new")
	c.post("/receipts", url.Values{"kind": {"expense"}, "date": {"2026-05-01"}, "supplier": {"Elektro"}, "description": {"Drucker"},
		"category": {"anlage"}, "gross": {"1190,00"}, "rate": {"19"}})
	_, body = c.get("/reports/euer?jahr=2026")
	if !strings.Contains(body, "Nutzungsdauer fehlt") {
		t.Errorf("Prüfliste ohne fehlende Nutzungsdauer")
	}
	if rs, _ := st.Receipts(store.ReceiptFilter{Limit: -1}); len(rs) != 2 {
		t.Errorf("Belege: %d", len(rs))
	}
}

// Prüfliste der EÜR: offene Rechnungen allein lösen den Kasten aus; Rechnungen mit anderer
// Kleinunternehmer-Kennzeichen, das nicht zum eingetragenen Zeitraum passt, werden angemahnt.
func TestEURChecklistModeAndOpen(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	set, _ := st.Settings()
	render := func(inv *store.Invoice, _ store.Settings) ([]byte, []byte, error) {
		return []byte("%PDF"), []byte("<x/>"), nil
	}
	inv := &store.Invoice{CustName: "Kunde GmbH", CustStreet: "Weg 1", CustZip: "54321", CustCity: "Köln", IssueDate: "2025-06-02",
		SmallBusiness: set.SmallBusiness, Items: []store.Item{{Description: "Leistung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900}}}
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Finalize(inv.ID, render); err != nil {
		t.Fatal(err)
	}
	_, body := c.get("/reports/euer?jahr=2025")
	if !strings.Contains(body, "Vor dem Abschluss prüfen") || !strings.Contains(body, "1 Rechnung(en) aus 2025 sind noch offen") {
		t.Error("offene Rechnung nicht in der Prüfliste")
	}
	if strings.Contains(body, "passen nicht zu den eingetragenen Kleinunternehmer-Zeiträumen") {
		t.Error("Hinweis auf Einstellung ohne Wechsel")
	}
	set.SmallBusiness = !set.SmallBusiness
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	_, body = c.get("/reports/euer?jahr=2025")
	if !strings.Contains(body, "passen nicht zu den eingetragenen Kleinunternehmer-Zeiträumen") {
		t.Error("Wechsel der Kleinunternehmer-Einstellung nicht angezeigt")
	}
	if _, body = c.get("/reports/anlagen?jahr=2025"); !strings.Contains(body, "passen nicht zu den eingetragenen Kleinunternehmer-Zeiträumen") {
		t.Error("Anlageverzeichnis ohne Hinweis")
	}
}
