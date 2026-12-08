package web

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/auth"
	"billbird/internal/store"
)

// Teilzahlungen über Oberfläche, Bankabgleich und API.
func TestFlowPartialPayments(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde AG"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})

	// 3 × 99,99 = 299,97 + 56,99 USt = 356,96
	newInvoice(t, c, nil)
	c.get("/invoices/1")
	c.post("/invoices/1/finalize", nil)
	inv, _ := st.Invoice(1)
	if inv.GrossCents != 35696 {
		t.Fatalf("Brutto %d", inv.GrossCents)
	}

	// Teilzahlung über das Formular: 100,00 → offen 256,96
	c.get("/invoices/1")
	_, body, _ := c.post("/invoices/1/paid", url.Values{"paid": {"1"}, "paid_at": {"2026-03-05"}, "amount": {"100,00"}})
	if !strings.Contains(body, "Noch offen: 256,96 €") || !strings.Contains(body, "teilweise bezahlt") {
		t.Errorf("Teilzahlung: %s", flashOf(body))
	}
	// mehr als offen: abgelehnt
	_, body, _ = c.post("/invoices/1/paid", url.Values{"paid": {"1"}, "paid_at": {"2026-03-06"}, "amount": {"300,00"}})
	if !strings.Contains(body, "höher als der offene Betrag") {
		t.Errorf("Überzahlung: %s", flashOf(body))
	}

	// Bank: Rechnungsnummer im Zweck, 56,96 → Teilzahlung; Rest 200,00 → bezahlt
	c.get("/bank")
	upload(t, c, "Buchungstag;Wert;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;Betrag;Währung\n"+
		"10.03.2026;10.03.2026;Kunde AG;Teilbetrag "+inv.Number+";DE11;56,96;EUR\n"+
		"20.03.2026;20.03.2026;Kunde AG;Rest "+inv.Number+";DE11;200,00;EUR\n")
	inv, _ = st.Invoice(1)
	ps, _ := st.Payments(1)
	if inv.Status != "paid" || inv.PaidAt != "2026-03-20" || len(ps) != 3 || ps[1].BankTxID == 0 || ps[2].AmountCents != 20000 {
		t.Fatalf("nach Bankimport: %s %q %+v", inv.Status, inv.PaidAt, ps)
	}
	_, body = c.get("/invoices/1")
	for _, want := range []string{"Zahlungen", "100,00 €", "56,96 €", "200,00 €", "Bank"} {
		if !strings.Contains(body, want) {
			t.Errorf("Rechnungsseite ohne %q", want)
		}
	}

	// Bankbuchung zurücksetzen → nur diese Zahlung entfällt, Rechnung wieder offen
	c.get("/bank")
	c.post("/bank/"+itoa64(ps[2].BankTxID)+"/status", url.Values{"status": {"new"}})
	inv, _ = st.Invoice(1)
	if inv.Status != "open" || inv.PaidCents != 15696 || inv.OpenCents() != 20000 {
		t.Errorf("nach Zurücksetzen: %s bezahlt %d offen %d", inv.Status, inv.PaidCents, inv.OpenCents())
	}
	// einzelne Zahlung zurücknehmen
	c.get("/invoices/1")
	c.post("/payments/"+itoa64(ps[0].ID)+"/delete", nil)
	inv, _ = st.Invoice(1)
	if inv.PaidCents != 5696 {
		t.Errorf("nach Zurücknehmen: bezahlt %d", inv.PaidCents)
	}
	// manuell zuordnen mit Mehrbetrag: nur der offene Betrag wird verbucht
	c.get("/bank")
	_, body, _ = c.post("/bank/"+itoa64(ps[2].BankTxID)+"/assign", url.Values{"invoice_id": {"1"}})
	inv, _ = st.Invoice(1)
	if inv.Status != "open" || inv.OpenCents() != 10000 || !strings.Contains(body, "Teilzahlung über 200,00 €") {
		t.Errorf("Zuordnung: %s offen %d – %s", inv.Status, inv.OpenCents(), flashOf(body))
	}

	// API: Teilzahlung und Rest
	tok := "erp_" + auth.RandomToken(32)
	st.CreateAPIToken("test", hashToken(tok))
	call := func(body string) (int, []byte) {
		req, _ := http.NewRequest("POST", c.base+"/api/v1/invoices/1/paid", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	if code, b := call(`{"paid_at":"2026-03-25","amount_cents":20000}`); code != 400 {
		t.Errorf("API Überzahlung: %d %s", code, b)
	}
	if code, b := call(`{"paid_at":"2026-03-25","amount_cents":4000}`); code != 200 || !bytes.Contains(b, []byte(`"open_cents":6000`)) || !bytes.Contains(b, []byte(`"status":"open"`)) {
		t.Errorf("API Teilzahlung: %d %s", code, b)
	}
	if code, b := call(`{"paid_at":"2026-03-26"}`); code != 200 || !bytes.Contains(b, []byte(`"status":"paid"`)) || !bytes.Contains(b, []byte(`"paid_cents":35696`)) {
		t.Errorf("API Rest: %d %s", code, b)
	}
	if rs, _ := st.Invoices(store.InvoiceFilter{Status: "paid"}); len(rs) != 1 {
		t.Errorf("bezahlt: %d", len(rs))
	}
}
