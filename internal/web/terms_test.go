package web

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// Zahlungsbedingungen je Kunde über die Oberfläche.
func TestFlowCustomerTerms(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.get("/customers/new")
	base := url.Values{"name": {"Langsam GmbH"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}}
	for name, extra := range map[string]url.Values{
		"Ziel Text":         {"payment_days": {"bald"}},
		"Ziel > 365":        {"payment_days": {"400"}},
		"eigenes ohne Wert": {"skonto_mode": {"own"}},
		"Skonto > Ziel":     {"payment_days": {"10"}, "skonto_mode": {"own"}, "skonto": {"2"}, "skonto_days": {"20"}},
	} {
		f := url.Values{}
		for k, v := range base {
			f[k] = v
		}
		for k, v := range extra {
			f[k] = v
		}
		if _, body, _ := c.post("/customers", f); !strings.Contains(body, `class="flash error"`) {
			t.Errorf("%s angenommen", name)
		}
	}
	if l, _ := st.Customers(true, ""); len(l) != 0 {
		t.Fatalf("ungültiger Kunde gespeichert")
	}
	f := url.Values{"payment_days": {"30"}, "skonto_mode": {"own"}, "skonto": {"3"}, "skonto_days": {"10"}}
	for k, v := range base {
		f[k] = v
	}
	_, body, path := c.post("/customers", f)
	if path != "/customers/1" || !strings.Contains(body, "zahlbar in 30 Tagen, 3 % Skonto bei Zahlung in 10 Tagen") {
		t.Fatalf("Kunde: %s %s", path, flashOf(body))
	}
	c.post("/customers", url.Values{"name": {"Normal AG"}})

	// neue Rechnung für den Kunden: Skonto vorbelegt, Optionen tragen die Bedingungen für den Kundenwechsel
	_, body = c.get("/invoices/new?customer=1")
	mustAll(t, "Rechnungsformular", body, `name="skonto" inputmode="decimal" placeholder="–" value="3"`, `data-payment-days="30" data-skonto="3" data-skonto-days="10"`,
		`data-payment-days="14" data-skonto="" data-skonto-days=""`, `<span data-payment-days>+30</span>`)
	_, _, path = c.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {"2026-12-07"}, "item_desc": {"X"}, "item_qty": {"1"},
		"item_price": {"100"}, "item_rate": {"19"}, "skonto": {"3"}, "skonto_days": {"10"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	if inv, _ := st.Invoice(id); inv.DueDate != "2027-01-06" || inv.SkontoBP != 300 || inv.SkontoDays != 10 {
		t.Errorf("Rechnung: %s %d %d", inv.DueDate, inv.SkontoBP, inv.SkontoDays)
	}
}
