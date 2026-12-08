package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/auth"
)

// Forderungsausfall über die Oberfläche: 119,00 (100,00 + 19,00 USt.), 19,00 gezahlt, Rest 100,00 ausgebucht.
// USt. auf die Zahlung 19,00 × 19,00 / 119,00 = 3,0336 → 3,03; auf den Ausfall 19,00 − 3,03 = 15,97, netto 84,03.
func TestFlowWriteOff(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	_, _, path := c.post("/invoices", url.Values{"customer_id": {"1"}, "issue_date": {"2026-11-02"}, "item_desc": {"Beratung"},
		"item_qty": {"1"}, "item_price": {"100"}, "item_rate": {"19"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	c.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)
	c.post(fmt.Sprintf("/invoices/%d/paid", id), url.Values{"paid": {"1"}, "paid_at": {"2026-11-20"}, "amount": {"19,00"}})
	base := fmt.Sprintf("/invoices/%d", id)
	if _, body := c.get(base); !strings.Contains(body, "Forderungsausfall ausbuchen") || !strings.Contains(body, "<strong>100,00 €</strong> ausbuchen") {
		t.Fatal("Ausbuchen fehlt auf der offenen Rechnung")
	}
	if _, body, _ := c.post(base+"/writeoff", url.Values{"date": {"2026-11-19"}, "note": {"x"}}); !strings.Contains(flashOf(body), "vor der letzten Zahlung") {
		t.Errorf("vor der Zahlung: %s", flashOf(body))
	}
	_, body, _ := c.post(base+"/writeoff", url.Values{"date": {"2026-12-01"}, "note": {"Insolvenz"}})
	if !strings.Contains(flashOf(body), "100,00 € als Forderungsausfall ausgebucht") {
		t.Fatalf("ausbuchen: %s", flashOf(body))
	}
	if !strings.Contains(body, `badge writtenoff">ausgebucht`) || !strings.Contains(body, "netto 84,03 €, USt. 15,97 €") ||
		!strings.Contains(body, "Insolvenz") || strings.Contains(body, "Forderungsausfall ausbuchen</summary>") {
		t.Error("Anzeige nach dem Ausbuchen")
	}
	if _, list := c.get("/invoices"); !strings.Contains(list, `badge writtenoff">ausgebucht`) {
		t.Error("Liste ohne Kennzeichnung")
	}
	inv, _ := st.Invoice(id)
	if inv.Status != "paid" || inv.WrittenOffCents != 10000 || inv.PaidCents != 1900 {
		t.Errorf("gespeichert: %s %d %d", inv.Status, inv.WrittenOffCents, inv.PaidCents)
	}
	// API nennt den ausgebuchten Betrag
	tok := "erp_" + auth.RandomToken(32)
	st.CreateAPIToken("test", hashToken(tok))
	req, _ := http.NewRequest("GET", c.base+"/api/v1"+base, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `"status":"paid","kind":"invoice"`) || !strings.Contains(string(b), `"paid_cents":1900,"open_cents":0,"skonto_cents":0,"written_off_cents":10000`) {
		t.Errorf("API: %s", b)
	}
	if _, body, _ := c.post(base+"/cancel", nil); !strings.Contains(flashOf(body), "Ausbuchung zurücknehmen") {
		t.Errorf("Storno einer ausgebuchten Rechnung: %s", flashOf(body))
	}
	if _, body, _ := c.post(base+"/writeoff/delete", nil); !strings.Contains(flashOf(body), "wieder offen") {
		t.Errorf("zurücknehmen: %s", flashOf(body))
	}
	if inv, _ = st.Invoice(id); inv.Status != "open" || inv.OpenCents() != 10000 {
		t.Errorf("wieder offen: %s %d", inv.Status, inv.OpenCents())
	}
}
