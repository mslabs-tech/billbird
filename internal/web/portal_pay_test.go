package web

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/store"
)

func TestPaymentLink(t *testing.T) {
	for _, c := range []struct {
		tpl, number string
		cents       int64
		want        string
	}{
		{"", "RE-1", 100, ""},
		{"https://pay.example.com/?ref={nummer}&amount={betrag}", "RE-2026-0001", 11900, "https://pay.example.com/?ref=RE-2026-0001&amount=119.00"},
		{"https://pay.example.com/{cent}?r={nummer}", "RE 7/1&x", 5, "https://pay.example.com/5?r=RE+7%2F1%26x"},
		{"https://pay.example.com/{betrag}", "X", 123456789, "https://pay.example.com/1234567.89"},
	} {
		if got := PaymentLink(c.tpl, c.number, c.cents); got != c.want {
			t.Errorf("PaymentLink(%q, %q, %d) = %q, want %q", c.tpl, c.number, c.cents, got, c.want)
		}
	}
	for tpl, ok := range map[string]bool{
		"": true, "https://pay.example.com/?ref={nummer}": true, "https://pay.example.com/x": true,
		"http://pay.example.com/": false, "javascript:alert(1)": false, "pay.example.com": false, "https:///x": false,
		"https://user:pw@pay.example.com/": false, "https://pay.example.com/a b": false, `https://pay.example.com/"x`: false,
		"https://pay.example.com/" + strings.Repeat("a", 500): false,
	} {
		if got := paymentURLError(tpl) == ""; got != ok {
			t.Errorf("paymentURLError(%q) ok = %v, want %v", tpl, got, ok)
		}
	}
}

// Bezahlen im Portal: Bankdaten, GiroCode und Zahlungslink nur für offene Rechnungen des Links, mit offenem Rest
// nach Teilzahlung, Skonto-Hinweis innerhalb der Frist und Hinweis auf Mahngebühren.
func TestPortalPayment(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	c.post("/customers", url.Values{"name": {"Kunde A"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.post("/customers", url.Values{"name": {"Kunde B"}, "street": {"Weg 2"}, "zip": {"10115"}, "city": {"Berlin"}})
	a1, a2, b1 := portalInvoice(t, c, "1"), portalInvoice(t, c, "1"), portalInvoice(t, c, "2") // je 119,00 €
	invA1, _ := st.Invoice(a1)
	invA2, _ := st.Invoice(a2)
	if invA1.GrossCents != 11900 {
		t.Fatalf("Brutto %d", invA1.GrossCents)
	}

	// Zahlungslink: ungültige Vorlage abgelehnt, gültige gespeichert
	if _, body, _ := c.post("/settings", url.Values{"payment_url": {"http://pay.example.com/{nummer}"}}); !strings.Contains(body, "Zahlungslink: bitte eine vollständige Adresse mit https://") {
		t.Error("http-Zahlungslink nicht abgelehnt")
	}
	set, _ := st.Settings()
	if set.PaymentURL != "" {
		t.Fatal("ungültiger Zahlungslink gespeichert")
	}
	set.PaymentURL = "https://pay.example.com/?ref={nummer}&amount={betrag}"
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if _, body := c.get("/settings"); !strings.Contains(body, `name="payment_url" type="url" value="https://pay.example.com/?ref={nummer}&amp;amount={betrag}"`) {
		t.Error("Zahlungslink fehlt im Formular")
	}

	// a1 teilweise bezahlt (19,00 €), a2 ganz bezahlt
	if _, err := st.AddPayment(a1, "2026-03-05", 1900, 0, "manual", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddPayment(a2, "2026-03-05", 11900, 0, "manual", ""); err != nil {
		t.Fatal(err)
	}

	_, body, _ := c.post("/portal/links", url.Values{"kind": {"customer"}, "id": {"1"}})
	custURL := portalURLRe.FindString(body)
	_, page := anon(t, custURL)
	for _, want := range []string{
		"Offene Rechnungen bezahlen",
		"Rechnung " + invA1.Number + ": 100,00 € offen",
		`href="#zahlen-` + fmt.Sprint(a1) + `">bezahlen</a>`,
		"<dt>Empfänger</dt><dd>Test GmbH</dd>",
		"<code>DE02 1203 0000 0000 2020 51</code>",
		"<dt>BIC</dt><dd><code>BYLADEM1001</code></dd>",
		"<dt>Betrag</dt><dd>100,00 €</dd>",
		"<dt>Verwendungszweck</dt><dd>" + invA1.Number + "</dd>",
		fmt.Sprintf(`src="/p/%s/rechnung/%d/girocode"`, custURL[strings.LastIndex(custURL, "/")+1:], a1),
		`href="https://pay.example.com/?ref=` + invA1.Number + `&amp;amount=100.00" rel="noopener noreferrer"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("Portal: %q fehlt", want)
		}
	}
	if strings.Contains(page, "Rechnung "+invA2.Number+":") || strings.Contains(page, "Skonto") || strings.Contains(page, "Mahngebühren") {
		t.Error("bezahlte Rechnung, Skonto oder Mahngebühren angezeigt")
	}

	resp, png := anon(t, fmt.Sprintf("%s/rechnung/%d/girocode", custURL, a1))
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(png, "\x89PNG") {
		t.Errorf("GiroCode: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, id := range []int64{a2, b1, 9999} { // bezahlt, fremd, unbekannt
		if resp, _ := anon(t, fmt.Sprintf("%s/rechnung/%d/girocode", custURL, id)); resp.StatusCode != 404 {
			t.Errorf("GiroCode für Rechnung %d: %d", id, resp.StatusCode)
		}
	}

	// ohne IBAN und ohne Zahlungslink kein Abschnitt; die IBAN der Rechnung kommt aus den festgeschriebenen Firmendaten
	set.IBAN, set.PaymentURL = "", ""
	st.SaveSettings(set)
	if _, page := anon(t, custURL); !strings.Contains(page, "<code>DE02 1203 0000 0000 2020 51</code>") || strings.Contains(page, "Online bezahlen") {
		t.Error("IBAN nicht aus dem Schnappschuss der Rechnung bzw. Link trotz leerer Vorlage")
	}
	c.post("/customers", url.Values{"name": {"Kunde C"}, "street": {"Weg 3"}, "zip": {"10115"}, "city": {"Berlin"}})
	portalInvoice(t, c, "3")
	_, body, _ = c.post("/portal/links", url.Values{"kind": {"customer"}, "id": {"3"}})
	if _, page := anon(t, portalURLRe.FindString(body)); strings.Contains(page, "Offene Rechnungen bezahlen") || strings.Contains(page, "girocode") {
		t.Error("Zahlungsabschnitt ohne IBAN und ohne Zahlungslink")
	}
	set.IBAN = "DE02120300000000202051"
	st.SaveSettings(set)

	// Skonto: 2 % auf 119,00 € = 2,38 € → 116,62 €, nur innerhalb der Frist und solange nichts gezahlt ist
	_, _, path := c.post("/invoices", url.Values{"customer_id": {"2"}, "issue_date": {store.Today()}, "item_desc": {"Leistung"},
		"item_qty": {"1"}, "item_price": {"100"}, "item_rate": {"19"}, "skonto": {"2"}, "skonto_days": {"7"}})
	var sk int64
	fmt.Sscanf(path, "/invoices/%d", &sk)
	c.post(fmt.Sprintf("/invoices/%d/finalize", sk), nil)
	_, body, _ = c.post("/portal/links", url.Values{"kind": {"invoice"}, "id": {fmt.Sprint(sk)}})
	skURL := portalURLRe.FindString(body)
	if _, page := anon(t, skURL); !strings.Contains(page, "2 % Skonto abziehen und überweisen nur <strong>116,62 €</strong>") {
		t.Errorf("Skonto-Hinweis fehlt:\n%s", page)
	}
	st.AddPayment(sk, store.Today(), 1000, 0, "manual", "")
	if _, page := anon(t, skURL); strings.Contains(page, "Skonto abziehen") || !strings.Contains(page, "<dt>Betrag</dt><dd>109,00 €</dd>") {
		t.Error("Skonto nach Teilzahlung bzw. offener Rest falsch")
	}

	// Mahngebühren: 5,00 € je Mahnung (Stufe 1), nicht im Betrag enthalten
	set.DunningFees = [4]int64{0, 500, 0, 0}
	st.SaveSettings(set)
	_, body, _ = c.post(fmt.Sprintf("/invoices/%d/dunnings", b1), url.Values{"level": {"1"}, "issue_date": {"2026-04-01"}})
	if _, err := st.Dunnings(b1); err != nil {
		t.Fatal(err)
	}
	_, body, _ = c.post("/portal/links", url.Values{"kind": {"invoice"}, "id": {fmt.Sprint(b1)}})
	if _, page := anon(t, portalURLRe.FindString(body)); !strings.Contains(page, "Mahngebühren von 5,00 €") || !strings.Contains(page, "<dt>Betrag</dt><dd>119,00 €</dd>") {
		t.Errorf("Mahngebühren:\n%s", page)
	}
}
