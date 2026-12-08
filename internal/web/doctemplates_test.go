package web

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// Textvorlagen: anlegen, prüfen, im Entwurf wählen, beim Anlegen übernehmen, löschen.
func TestFlowDocTemplates(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	if _, body := c.get("/settings"); !strings.Contains(body, `href="/settings/vorlagen"`) {
		t.Error("Link in den Einstellungen fehlt")
	}
	_, body := c.get("/settings/vorlagen")
	if !strings.Contains(body, "Noch keine Vorlagen") {
		t.Fatal("leere Liste")
	}
	for name, f := range map[string]url.Values{
		"Bitte einen Namen":       {"kind": {"invoice"}, "name": {" "}, "intro": {"x"}},
		"Die Vorlage ist leer":    {"kind": {"invoice"}, "name": {"Leer"}},
		"unbekannte Dokumentart":  {"kind": {"mahnung"}, "name": {"X"}, "intro": {"x"}},
		"Der Name ist zu lang":    {"kind": {"invoice"}, "name": {strings.Repeat("n", 81)}, "intro": {"x"}},
		"Der Betreff ist zu lang": {"kind": {"invoice"}, "name": {"X"}, "subject": {strings.Repeat("b", 201)}},
		"höchstens 10000 Zeichen": {"kind": {"invoice"}, "name": {"X"}, "intro": {strings.Repeat("ä", 10001)}},
	} {
		if _, body, _ := c.post("/settings/vorlagen", f); !strings.Contains(body, name) {
			t.Errorf("%s: %s", name, flashOf(body))
		}
	}
	if list, _ := st.DocTemplates(""); len(list) != 0 {
		t.Fatalf("ungültige Vorlage gespeichert: %+v", list)
	}

	wartung := url.Values{"kind": {"invoice"}, "name": {"Wartung"}, "subject": {"Wartungsvertrag {nummer}"},
		"intro": {"Für die Wartung im Vertragszeitraum berechnen wir:"}, "closing": {"Zahlbar bis {faellig}.\n\nViele Grüße"}}
	if _, body, _ := c.post("/settings/vorlagen", wartung); !strings.Contains(flashOf(body), "Vorlage „Wartung“ gespeichert") {
		t.Fatalf("anlegen: %s", flashOf(body))
	}
	if _, body, _ := c.post("/settings/vorlagen", wartung); !strings.Contains(body, "Es gibt schon eine Vorlage „Wartung“ für Rechnung") {
		t.Error("doppelter Name angenommen")
	}
	// gleicher Name für Angebote ist erlaubt
	c.post("/settings/vorlagen", url.Values{"kind": {"quote"}, "name": {"Wartung"}, "intro": {"Gern bieten wir die Wartung an:"}})
	inv, _ := st.DocTemplates("invoice")
	quo, _ := st.DocTemplates("quote")
	if len(inv) != 1 || len(quo) != 1 {
		t.Fatalf("Vorlagen: %d/%d", len(inv), len(quo))
	}

	// Auswahl im Rechnungsentwurf (nur Rechnungsvorlagen) und Übernahme beim Anlegen
	c.post("/customers", url.Values{"name": {"Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	_, body = c.get("/invoices/new")
	if !strings.Contains(body, "data-doc-template") || !strings.Contains(body, `data-subject="Wartungsvertrag {nummer}"`) ||
		strings.Contains(body, "Gern bieten wir") {
		t.Error("Auswahl im Rechnungsformular")
	}
	_, body = c.get(fmt.Sprintf("/invoices/new?vorlage=%d", inv[0].ID))
	if !strings.Contains(body, `name="subject" value="Wartungsvertrag {nummer}"`) || !strings.Contains(body, "Für die Wartung im Vertragszeitraum") ||
		!strings.Contains(body, "Zahlbar bis {faellig}.") {
		t.Error("Vorlage beim Anlegen nicht übernommen")
	}
	// Angebotsvorlage im Rechnungsformular wird ignoriert
	if _, body = c.get(fmt.Sprintf("/invoices/new?vorlage=%d", quo[0].ID)); strings.Contains(body, `name="intro" rows="3">Gern bieten`) {
		t.Error("fremde Vorlage übernommen")
	}
	_, body = c.get(fmt.Sprintf("/quotes/new?vorlage=%d", quo[0].ID))
	if !strings.Contains(body, "Gern bieten wir die Wartung an:") || strings.Contains(body, `data-subject="Wartungsvertrag`) {
		t.Error("Angebotsvorlage")
	}

	// Rechnung mit den Texten speichern und festschreiben; danach Vorlage ändern und löschen – Rechnung bleibt
	_, _, path := c.post("/invoices", url.Values{"customer_id": {"1"}, "subject": {"Wartungsvertrag {nummer}"}, "intro": {wartung.Get("intro")},
		"closing": {wartung.Get("closing")}, "item_desc": {"Wartung"}, "item_qty": {"1"}, "item_price": {"100"}, "item_rate": {"19"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	edit := url.Values{"id": {fmt.Sprint(inv[0].ID)}, "kind": {"quote"}, "name": {"Wartung neu"}, "intro": {"Neuer Text"}}
	if _, body, _ := c.post("/settings/vorlagen", edit); !strings.Contains(flashOf(body), "Vorlage „Wartung neu“ gespeichert") {
		t.Errorf("ändern: %s", flashOf(body))
	}
	if t2, _ := st.DocTemplate(inv[0].ID); t2.Kind != "invoice" || t2.Name != "Wartung neu" || t2.Intro != "Neuer Text" {
		t.Errorf("geändert: %+v", t2)
	}
	c.post(fmt.Sprintf("/settings/vorlagen/%d/delete", inv[0].ID), nil)
	if _, err := st.DocTemplate(inv[0].ID); err == nil {
		t.Error("nicht gelöscht")
	}
	got, _ := st.Invoice(id)
	if got.FinalizedAt == "" || got.Intro != wartung.Get("intro") || got.Subject != "Wartungsvertrag {nummer}" {
		t.Errorf("Rechnung verändert: %+v", got.Intro)
	}

	// Sicherheit
	if code, _, _ := c.post(fmt.Sprintf("/settings/vorlagen/%d/delete", quo[0].ID), url.Values{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	if logs, _ := st.AuditLog(50); !strings.Contains(fmt.Sprint(logs), "textvorlage angelegt") || !strings.Contains(fmt.Sprint(logs), "textvorlage gelöscht") {
		t.Error("nicht protokolliert")
	}
}
