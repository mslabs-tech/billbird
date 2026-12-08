package web

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	billmail "billbird/internal/mail"
)

// Ansprechpartner: anlegen, ändern, Cc-Vorbelegung im Versandformular, löschen.
func TestFlowPersons(t *testing.T) {
	port, _ := fakeSMTP(t)
	st, c := setupWith(t, func(cfg *Config) {
		cfg.Mail = billmail.Config{Host: "127.0.0.1", Port: port, From: "rechnung@test.example", Mode: "none"}
	})
	login(t, c)
	c.post("/customers", url.Values{"name": {"Muster AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}, "email": {"info@muster.example"}})
	if _, body := c.get("/customers/1"); !strings.Contains(body, "Noch keine weiteren Ansprechpartner") {
		t.Fatal("Karte fehlt")
	}
	if _, body, _ := c.post("/customers/1/persons", url.Values{"name": {"Erika"}, "copy_docs": {"1"}}); !strings.Contains(flashOf(body), "Nicht gespeichert") {
		t.Error("Kopie ohne E-Mail angenommen")
	}
	_, body, path := c.post("/customers/1/persons", url.Values{"name": {"Erika Beispiel"}, "role": {"Buchhaltung"}, "email": {"buha@muster.example"}, "copy_docs": {"1"}})
	if !strings.Contains(flashOf(body), "gespeichert") || path != "/customers/1" || !strings.Contains(body, "buha@muster.example") {
		t.Fatalf("anlegen: %s %s", path, flashOf(body))
	}
	c.post("/customers/1/persons", url.Values{"name": {"Anna Einkauf"}, "email": {"einkauf@muster.example"}})
	// Versandformular: Cc vorbelegt, Schnellauswahl für beide
	id := portalInvoice(t, c, "1")
	_, body = c.get(fmt.Sprintf("/invoices/%d", id))
	if !strings.Contains(body, `name="cc" value="buha@muster.example"`) || !strings.Contains(body, `data-add-cc="einkauf@muster.example"`) {
		t.Error("Cc-Vorbelegung/Schnellauswahl fehlt")
	}
	// ändern über person_id; fremde ID eines anderen Kunden geht nicht
	ps, _ := st.Persons("customer", 1)
	var erika int64
	for _, p := range ps {
		if p.Name == "Erika Beispiel" {
			erika = p.ID
		}
	}
	c.post("/customers", url.Values{"name": {"Andere GmbH"}, "street": {"Weg 2"}, "zip": {"10115"}, "city": {"Berlin"}})
	if code, _, _ := c.post("/customers/2/persons", url.Values{"person_id": {fmt.Sprint(erika)}, "name": {"Übernommen"}}); code != 404 {
		t.Errorf("fremde Person geändert: %d", code)
	}
	c.post("/customers/1/persons", url.Values{"person_id": {fmt.Sprint(erika)}, "name": {"Erika Beispiel"}, "email": {"buha@muster.example"}})
	if got := st.CopyEmails(1); len(got) != 0 {
		t.Errorf("Kopie nicht abgewählt: %v", got)
	}
	if _, body, _ := c.post(fmt.Sprintf("/persons/%d/delete", erika), nil); !strings.Contains(flashOf(body), "gelöscht") {
		t.Errorf("löschen: %s", flashOf(body))
	}
	// Lieferant
	c.post("/suppliers", url.Values{"name": {"Druckerei"}})
	if _, body, _ := c.post("/suppliers/1/persons", url.Values{"name": {"Vertrieb"}, "copy_docs": {"1"}, "email": {"v@druck.example"}}); !strings.Contains(flashOf(body), "nur bei Kunden") {
		t.Errorf("Lieferant mit Kopie: %s", flashOf(body))
	}
	if _, body, _ := c.post("/suppliers/1/persons", url.Values{"name": {"Vertrieb"}, "email": {"v@druck.example"}}); !strings.Contains(body, "v@druck.example") {
		t.Error("Lieferanten-Ansprechpartner fehlt")
	}
}
