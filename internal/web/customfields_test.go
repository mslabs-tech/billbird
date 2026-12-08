package web

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
)

// Eigene Felder: anlegen, im Kunden- und Lieferantenformular erfassen, auf der Rechnung im Infoblock.
func TestFlowCustomFields(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	_, body := c.get("/settings/felder")
	if !strings.Contains(body, "Noch keine Felder") {
		t.Fatal("Seite")
	}
	if _, body, _ := c.post("/settings/felder", url.Values{"entity": {"supplier"}, "label": {"Kundennr."}, "on_documents": {"1"}}); !strings.Contains(body, "nur Kundenfelder") {
		t.Errorf("Lieferantenfeld auf Dokumenten: %s", flashOf(body))
	}
	if _, body, _ := c.post("/settings/felder", url.Values{"entity": {"customer"}, "label": {"Bestellnr."}, "on_documents": {"1"}}); !strings.Contains(flashOf(body), "Feld „Bestellnr.“ gespeichert") {
		t.Fatalf("anlegen: %s", flashOf(body))
	}
	c.post("/settings/felder", url.Values{"entity": {"supplier"}, "label": {"Kundennr."}})
	cf, _ := st.CustomFields("customer")
	sf, _ := st.CustomFields("supplier")
	if len(cf) != 1 || len(sf) != 1 {
		t.Fatalf("Felder: %d/%d", len(cf), len(sf))
	}

	// Kundenformular: Feld vorhanden, zu langer Wert abgelehnt (Eingaben bleiben), gültiger gespeichert
	_, body = c.get("/customers/new")
	if !strings.Contains(body, fmt.Sprintf(`name="cf_%d"`, cf[0].ID)) || !strings.Contains(body, "steht auf Rechnung und Angebot") {
		t.Fatal("Feld im Kundenformular fehlt")
	}
	cust := url.Values{"name": {"Kunde A"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}, "cf_form": {"1"},
		fmt.Sprintf("cf_%d", cf[0].ID): {strings.Repeat("9", 31)}}
	if _, body, _ := c.post("/customers", cust); !strings.Contains(body, "Bestellnr.: höchstens 30 Zeichen") || !strings.Contains(body, strings.Repeat("9", 31)) {
		t.Errorf("zu lang: %s", flashOf(body))
	}
	if cs, _ := st.Customers(true, ""); len(cs) != 0 {
		t.Fatal("Kunde trotz Fehler angelegt")
	}
	cust.Set(fmt.Sprintf("cf_%d", cf[0].ID), "PO-4711")
	_, body, path := c.post("/customers", cust)
	if !strings.Contains(flashOf(body), "Kunde gespeichert") || !strings.Contains(body, `value="PO-4711"`) {
		t.Fatalf("Kunde: %s %s", path, flashOf(body))
	}
	// Formular ohne Marker (z. B. ältere Seite) lässt Werte unangetastet
	c.post("/customers/1", url.Values{"name": {"Kunde A"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	if fv, _ := st.FieldValues("customer", 1); fv[0].Value != "PO-4711" {
		t.Errorf("Wert ohne Marker gelöscht: %+v", fv)
	}

	// Rechnung: Infoblock im PDF
	c.post("/invoices", url.Values{"customer_id": {"1"}, "item_desc": {"X"}, "item_qty": {"1"}, "item_price": {"10"}, "item_rate": {"19"}})
	inv, _ := st.Invoice(1)
	if inv.CustFields != `[{"l":"Bestellnr.","v":"PO-4711"}]` {
		t.Fatalf("Schnappschuss: %s", inv.CustFields)
	}
	resp, _ := c.c.Get(c.base + "/invoices/1/pdf")
	pdf, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Errorf("Vorschau: %d", resp.StatusCode)
	}

	// Lieferant
	_, body = c.get("/suppliers/new")
	if !strings.Contains(body, fmt.Sprintf(`name="cf_%d"`, sf[0].ID)) || strings.Contains(body, fmt.Sprintf(`name="cf_%d"`, cf[0].ID)) {
		t.Error("Lieferantenformular zeigt falsche Felder")
	}
	_, body, _ = c.post("/suppliers", url.Values{"name": {"Hoster AG"}, "cf_form": {"1"}, fmt.Sprintf("cf_%d", sf[0].ID): {"K-123"},
		fmt.Sprintf("cf_%d", cf[0].ID): {"fremd"}})
	if !strings.Contains(body, "unbekanntes Feld") {
		t.Errorf("Kundenfeld am Lieferanten: %s", flashOf(body))
	}
	_, body, _ = c.post("/suppliers", url.Values{"name": {"Hoster AG"}, "cf_form": {"1"}, fmt.Sprintf("cf_%d", sf[0].ID): {"K-123"}})
	if !strings.Contains(flashOf(body), "Lieferant gespeichert") || !strings.Contains(body, `value="K-123"`) {
		t.Errorf("Lieferant: %s", flashOf(body))
	}

	// löschen und Sicherheit
	if code, _, _ := c.post(fmt.Sprintf("/settings/felder/%d/delete", cf[0].ID), url.Values{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	c.get("/settings/felder")
	if _, body, _ := c.post(fmt.Sprintf("/settings/felder/%d/delete", cf[0].ID), nil); !strings.Contains(flashOf(body), "mit allen Werten gelöscht") {
		t.Errorf("löschen: %s", flashOf(body))
	}
	if inv, _ := st.Invoice(1); inv.CustFields == "" {
		t.Error("Entwurf hat Schnappschuss verloren")
	}
	if logs, _ := st.AuditLog(50); !strings.Contains(fmt.Sprint(logs), "eigenes feld angelegt") || !strings.Contains(fmt.Sprint(logs), "eigenes feld gelöscht") {
		t.Error("nicht protokolliert")
	}
}
