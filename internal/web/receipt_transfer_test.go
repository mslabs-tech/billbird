package web

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"billbird/internal/einvoice"
	"billbird/internal/epc"
	"billbird/internal/store"
)

// Überweisungs-QR-Code für offene Ausgabenbelege.
func TestReceiptTransfer(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	if err := st.CreateSupplier(&store.Supplier{Name: "Hosting AG", IBAN: "DE89370400440532013000"}); err != nil {
		t.Fatal(err)
	}
	rc := &store.Receipt{Kind: "expense", Date: "2026-12-01", Supplier: "Hosting AG", ExternalNo: "RE 4711", Category: "software",
		NetCents: 1000, TaxCents: 190, GrossCents: 1190}
	if err := st.SaveReceipt(rc); err != nil || rc.SupplierID == 0 {
		t.Fatalf("Beleg: %v %+v", err, rc)
	}
	get := func(path string) (int, string, []byte) {
		resp, err := c.c.Get(c.base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Type"), b
	}

	_, body := c.get(fmt.Sprintf("/receipts/%d", rc.ID))
	mustAll(t, "Karte", body, "<h3>Überweisen</h3>", fmt.Sprintf(`src="/receipts/girocode/%d"`, rc.ID),
		"<code>DE89 3704 0044 0532 0130 00</code>", "<dd>11,90 €</dd>", "<dd>RE 4711</dd>")
	if code, ct, png := get(fmt.Sprintf("/receipts/girocode/%d", rc.ID)); code != 200 || ct != "image/png" || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Errorf("PNG: %d %s", code, ct)
	}
	payload := func(e *einvoice.Invoice) string {
		r, _ := st.Receipt(rc.ID)
		tr, hint := c.app.receiptTransfer(r, e)
		if tr == nil {
			return "hint:" + hint
		}
		p, _ := epc.Payload(*tr)
		return p
	}
	if got := payload(nil); got != "BCD\n002\n1\nSCT\n\nHosting AG\nDE89370400440532013000\nEUR11.90\n\n\nRE 4711" {
		t.Errorf("Inhalt: %q", got)
	}
	// E-Rechnung: ihre IBAN, Zahlungsreferenz und Zahlbetrag (nach Anzahlung 5,00 € → 6,90 €) haben Vorrang
	e := &einvoice.Invoice{IBAN: "DE02 1203 0000 0000 2020 51", PaymentRef: "Kd 99 / RE 4711", GrossCents: 1190, PayableCents: 690}
	if got := payload(e); got != "BCD\n002\n1\nSCT\n\nHosting AG\nDE02120300000000202051\nEUR6.90\n\n\nKd 99 / RE 4711" {
		t.Errorf("E-Rechnung: %q", got)
	}
	// ungültige IBAN in der E-Rechnung → die des Lieferanten; Beleg mit geändertem Betrag → Belegbetrag
	e = &einvoice.Invoice{IBAN: "DE00123", GrossCents: 2000, PayableCents: 1500}
	if got := payload(e); !strings.Contains(got, "DE89370400440532013000\nEUR11.90\n") {
		t.Errorf("Rückfall: %q", got)
	}

	// ohne Rechnungsnummer des Lieferanten: eigene Belegnummer als Verwendungszweck
	r2 := &store.Receipt{Kind: "expense", Date: "2026-12-01", Supplier: "Hosting AG", Category: "software", NetCents: 500, GrossCents: 500}
	st.SaveReceipt(r2)
	tr, _ := c.app.receiptTransfer(r2, nil)
	if tr == nil || tr.Reference != r2.Number || r2.Number != "B-2026-0002" {
		t.Errorf("Belegnummer: %+v %s", tr, r2.Number)
	}

	// Lieferant ohne IBAN: Hinweis mit Link, kein Bild
	r3 := &store.Receipt{Kind: "expense", Date: "2026-12-01", Supplier: "Papier GmbH", Category: "buero", NetCents: 500, GrossCents: 500}
	st.SaveReceipt(r3)
	_, body = c.get(fmt.Sprintf("/receipts/%d", r3.ID))
	mustAll(t, "ohne IBAN", body, "fehlt die IBAN des Lieferanten", fmt.Sprintf(`<a href="/suppliers/%d">beim Lieferanten eintragen</a>`, r3.SupplierID))
	if code, _, _ := get(fmt.Sprintf("/receipts/girocode/%d", r3.ID)); code != 404 {
		t.Errorf("PNG ohne IBAN: %d", code)
	}

	// bezahlt, Einnahme, Gutschrift: nichts
	st.SetReceiptPaid(rc.ID, "2026-12-05", "bank")
	_, body = c.get(fmt.Sprintf("/receipts/%d", rc.ID))
	if strings.Contains(body, "Überweisen") || strings.Contains(body, "IBAN des Lieferanten") {
		t.Error("bezahlt: Überweisung angeboten")
	}
	if code, _, _ := get(fmt.Sprintf("/receipts/girocode/%d", rc.ID)); code != 404 {
		t.Errorf("PNG bezahlt: %d", code)
	}
	inc := &store.Receipt{Kind: "income", Date: "2026-12-01", Supplier: "Zahler", Category: "einnahme_sonstige", NetCents: 500, GrossCents: 500}
	st.SaveReceipt(inc)
	credit := &store.Receipt{Kind: "expense", Date: "2026-12-01", Supplier: "Hosting AG", Category: "software", NetCents: -500, GrossCents: -500}
	st.SaveReceipt(credit)
	for name, r := range map[string]*store.Receipt{"Einnahme": inc, "Gutschrift": credit} {
		if tr, hint := c.app.receiptTransfer(r, nil); tr != nil || hint != "" {
			t.Errorf("%s: %+v %q", name, tr, hint)
		}
	}

	// ohne Anmeldung kein Bild
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	resp, err := anon.Get(fmt.Sprintf("%s/receipts/girocode/%d", c.base, r2.ID))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.Path != "/login" || resp.Header.Get("Content-Type") == "image/png" {
		t.Error("QR-Code ohne Anmeldung")
	}
}
