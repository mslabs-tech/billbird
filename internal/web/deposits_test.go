package web

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

// Angebot → Abschlagsrechnung (30 %) → festschreiben → Schlussrechnung aus dem Angebot mit Abzug.
func TestFlowDeposits(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/settings", url.Values{"company_name": {"Test GmbH"}, "street": {"Hauptstr. 1"}, "zip": {"12345"}, "city": {"Musterstadt"},
		"tax_number": {"123/456/78901"}, "iban": {"DE02120300000000202051"}, "payment_days": {"14"}})
	c.post("/customers", url.Values{"name": {"Bauherr GmbH"}, "street": {"Weg 1"}, "zip": {"54321"}, "city": {"Köln"}})
	c.post("/quotes", url.Values{"customer_id": {"1"}, "item_desc": {"Umbau"}, "item_qty": {"1"}, "item_price": {"10000"}, "item_rate": {"19"}, "action": {"issue"}})
	qs, _ := st.Quotes(store.QuoteFilter{})
	if len(qs) != 1 || qs[0].Number == "" {
		t.Fatalf("Angebot: %+v", qs)
	}
	q := qs[0]
	if _, body := c.get(fmt.Sprintf("/quotes/%d", q.ID)); !strings.Contains(body, "Abschlagsrechnung erstellen") {
		t.Fatal("Knopf fehlt")
	}
	if _, body, _ := c.post(fmt.Sprintf("/quotes/%d/deposit", q.ID), url.Values{"percent": {"120"}}); !strings.Contains(flashOf(body), "100 %") {
		t.Errorf("120 %%: %s", flashOf(body))
	}
	_, body, path := c.post(fmt.Sprintf("/quotes/%d/deposit", q.ID), url.Values{"percent": {"30"}})
	if !strings.Contains(flashOf(body), "Abschlagsrechnung als Entwurf") {
		t.Fatalf("Abschlag: %s %s", path, flashOf(body))
	}
	var depID int64
	fmt.Sscanf(path, "/invoices/%d", &depID)
	if !strings.Contains(body, `<option value="deposit" selected>`) || !strings.Contains(body, "Abschlag 30 % auf Angebot "+q.Number) {
		t.Error("Formular zeigt Abschlag nicht")
	}
	c.post(fmt.Sprintf("/invoices/%d/finalize", depID), nil)
	dep, _ := st.Invoice(depID)
	if dep.IsDraft() || dep.GrossCents != 357_000 {
		t.Fatalf("Abschlag festgeschrieben: %v %d", dep.IsDraft(), dep.GrossCents)
	}
	if _, body := c.get(fmt.Sprintf("/invoices/%d", depID)); !strings.Contains(body, "Abschlagsrechnung "+dep.Number) || !strings.Contains(body, "noch nicht abgezogen") {
		t.Error("Anzeige Abschlag")
	}
	_, body, path = c.post(fmt.Sprintf("/quotes/%d/invoice", q.ID), nil)
	if !strings.Contains(flashOf(body), "Schlussrechnung als Entwurf") {
		t.Fatalf("Schlussrechnung: %s", flashOf(body))
	}
	var finID int64
	fmt.Sscanf(path, "/invoices/%d", &finID)
	// Formular: Abzugsposition nicht als bearbeitbare Zeile, Abschlag angehakt, Zahlbetrag 8.330,00
	if strings.Contains(body, `value="Abzüglich Abschlagsrechnung`) || !strings.Contains(body, fmt.Sprintf(`name="deposit" value="%d" checked`, depID)) ||
		!strings.Contains(body, "8.330,00") {
		t.Error("Formular der Schlussrechnung")
	}
	// Speichern über das Formular (ohne Abschlag abzuwählen) behält den Abzug
	_, body, _ = c.post(fmt.Sprintf("/invoices/%d", finID), url.Values{"customer_id": {"1"}, "doc_type": {"final"}, "deposit": {fmt.Sprint(depID)},
		"item_desc": {"Umbau"}, "item_qty": {"1"}, "item_price": {"10000"}, "item_rate": {"19"}, "action": {"save"}})
	fin, _ := st.Invoice(finID)
	if fin.GrossCents != 833_000 || len(fin.Items) != 2 {
		t.Fatalf("gespeichert: %d %d %s", fin.GrossCents, len(fin.Items), flashOf(body))
	}
	// Abschlag abwählen: wieder volle Rechnung
	c.post(fmt.Sprintf("/invoices/%d", finID), url.Values{"customer_id": {"1"}, "doc_type": {"final"},
		"item_desc": {"Umbau"}, "item_qty": {"1"}, "item_price": {"10000"}, "item_rate": {"19"}, "action": {"save"}})
	if fin, _ = st.Invoice(finID); fin.GrossCents != 1_190_000 {
		t.Errorf("ohne Abzug: %d", fin.GrossCents)
	}
	_, body, _ = c.post(fmt.Sprintf("/invoices/%d", finID), url.Values{"customer_id": {"1"}, "doc_type": {"final"}, "deposit": {fmt.Sprint(depID)},
		"item_desc": {"Umbau"}, "item_qty": {"1"}, "item_price": {"10000"}, "item_rate": {"19"}, "action": {"finalize"}})
	fin, _ = st.Invoice(finID)
	if fin.IsDraft() || fin.GrossCents != 833_000 {
		t.Fatalf("festgeschrieben: %v %d %s", fin.IsDraft(), fin.GrossCents, flashOf(body))
	}
	if _, body := c.get(fmt.Sprintf("/invoices/%d", finID)); !strings.Contains(body, "Schlussrechnung "+fin.Number) || !strings.Contains(body, "Abschlag abgezogen") {
		t.Error("Anzeige Schlussrechnung")
	}
	if _, body := c.get(fmt.Sprintf("/invoices/%d", depID)); !strings.Contains(body, fin.Number) {
		t.Error("Abschlag verweist nicht auf die Schlussrechnung")
	}
	// Abschlag nicht stornierbar, solange abgezogen
	if _, body, _ := c.post(fmt.Sprintf("/invoices/%d/cancel", depID), nil); !strings.Contains(flashOf(body)+body, "zuerst die Schlussrechnung stornieren") {
		t.Errorf("Storno Abschlag: %s", flashOf(body))
	}
}
