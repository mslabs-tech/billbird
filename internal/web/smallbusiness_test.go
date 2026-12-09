package web

import (
	"strings"
	"testing"

	"billbird/internal/store"
)

// Kleinunternehmer-Zeiträume über die Einstellungen: nachtragen, wechseln, Fehler, löschen; die EÜR rechnet jedes
// Jahr mit seinem Status.
func TestSettingsSmallBusinessPeriods(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	set, _ := st.Settings()
	if set.SmallBusiness {
		t.Fatal("Vorgabe Kleinunternehmer")
	}
	// ein Beleg aus 2024 (mit Umsatzsteuer) und einer aus 2025: keine Ersteinrichtung mehr
	for _, d := range []string{"2024-05-02", "2025-05-02"} {
		if err := st.SaveReceipt(&store.Receipt{Kind: "expense", Date: d, PaidAt: d, Category: "software", Supplier: "Hoster",
			GrossCents: 11900, TaxCents: 1900, NetCents: 10000}); err != nil {
			t.Fatal(err)
		}
	}
	if _, body := c.get("/settings"); !strings.Contains(body, `name="small_business_from"`) || strings.Contains(body, "Kleinunternehmer-Zeiträume") {
		t.Fatal("Feld „Wechsel gilt ab“ fehlt bzw. Zeiträume ohne Wechsel angezeigt")
	}

	// Kleinunternehmer ab 01.01.2025 nachtragen
	f := baseSettingsForm(set)
	f.Set("small_business", "1")
	f.Set("small_business_from", "2025-01-01")
	_, body, _ := c.post("/settings", f)
	if !strings.Contains(body, "Ab 01.01.2025 gilt: Kleinunternehmer.") {
		t.Fatalf("nachtragen: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); !s2.SmallBusiness {
		t.Error("heute nicht Kleinunternehmer")
	}
	_, body = c.get("/settings")
	for _, want := range []string{"Kleinunternehmer-Zeiträume", "31.12.2024", "01.01.2025", "Letzten Wechsel löschen", `action="/settings/small-business/delete"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Einstellungen ohne %q", want)
		}
	}
	// EÜR: 2024 mit Vorsteuer, 2025 brutto
	if _, body = c.get("/reports/euer?jahr=2024"); !strings.Contains(body, "Gezahlte Vorsteuerbeträge") || !strings.Contains(body, "100,00 €") {
		t.Error("EÜR 2024 nicht mit Umsatzsteuer")
	}
	if _, body = c.get("/reports/euer?jahr=2025"); strings.Contains(body, "Gezahlte Vorsteuerbeträge") || !strings.Contains(body, "119,00 €") ||
		!strings.Contains(body, "Betriebseinnahmen als Kleinunternehmer (brutto)") {
		t.Error("EÜR 2025 nicht als Kleinunternehmer")
	}

	// Fehler: ungültiges Datum, Datum vor dem letzten Wechsel – nichts geändert
	f.Set("small_business", "")
	f.Set("small_business_from", "2025-02-30")
	if _, body, _ = c.post("/settings", f); !strings.Contains(body, "„gilt ab“ ist ungültig") {
		t.Errorf("ungültiges Datum: %s", flashOf(body))
	}
	f.Set("small_business_from", "2024-06-01")
	if _, body, _ = c.post("/settings", f); !strings.Contains(body, "nach dem letzten Wechsel (01.01.2025)") {
		t.Errorf("zu früh: %s", flashOf(body))
	}
	if tl, _ := st.SmallBusinessTimeline(); len(tl.Changes) != 1 {
		t.Errorf("Wechsel nach Fehlern: %+v", tl.Changes)
	}

	// Häkchen weg ohne Datum: Regelbesteuerung ab heute
	f.Set("small_business_from", "")
	if _, body, _ = c.post("/settings", f); !strings.Contains(body, "Ab "+germanDay(store.Today())+" gilt: Regelbesteuerung") {
		t.Errorf("Wechsel ab heute: %s", flashOf(body))
	}
	// Speichern ohne Änderung trägt nichts ein
	if _, body, _ = c.post("/settings", f); !strings.Contains(body, "Einstellungen gespeichert.") || strings.Contains(body, "gilt:") {
		t.Errorf("ohne Änderung: %s", flashOf(body))
	}
	if tl, _ := st.SmallBusinessTimeline(); len(tl.Changes) != 2 {
		t.Errorf("Wechsel: %+v", tl.Changes)
	}

	// Löschen: immer der letzte
	if _, body, _ = c.post("/settings/small-business/delete", nil); !strings.Contains(body, "Wechsel ab "+germanDay(store.Today())+" gelöscht") {
		t.Errorf("löschen: %s", flashOf(body))
	}
	c.post("/settings/small-business/delete", nil)
	if _, body, _ = c.post("/settings/small-business/delete", nil); !strings.Contains(body, "kein Wechsel eingetragen") {
		t.Errorf("ohne Wechsel löschen: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.SmallBusiness {
		t.Error("nach dem Löschen aller Wechsel nicht wieder Regelbesteuerung")
	}
}
