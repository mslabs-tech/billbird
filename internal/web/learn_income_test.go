package web

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"billbird/internal/store"
)

// Sonstige Einnahmen (z. B. Werbeerlöse über einen Zahlungsdienst) werden wie
// Ausgaben gelernt: Vorschlag in der Bankliste, ab genug Beispielen automatisch.
func TestLearnedOtherIncome(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	now := time.Now()
	day := func(d int) string { return now.AddDate(0, 0, -d).Format("2006-01-02") }
	const iban = "DE89370400440532013000"
	const payer = "Zahlungsdienst Europe S.A."

	// Ein Beispiel: 25,72 € als sonstige Einnahme mit 19 % (21,61 + 4,11) erfasst
	first := importTx(t, st, day(200), 2572, payer, iban, "Werbenetzwerk Auszahlung")
	rc := &store.Receipt{Kind: "income", Date: day(200), Supplier: "Werbenetzwerk", Description: "Werbeerlöse",
		Category: "einnahme_sonstige", NetCents: 2161, TaxCents: 411, GrossCents: 2572, PaidAt: day(200)}
	if err := st.SaveReceipt(rc); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkTransactionReceipt(first, rc.ID); err != nil {
		t.Fatal(err)
	}

	// Zweiter Eingang mit anderem Betrag: ein Beispiel reicht nicht für automatisch
	second := importTx(t, st, day(150), 18655, payer, iban, "Werbenetzwerk Auszahlung")
	c.post("/bank/process", nil)
	if tx, _ := st.Transaction(second); tx.ReceiptID != 0 {
		t.Fatal("unsicherer Vorschlag für einen Eingang wurde automatisch verbucht")
	}
	code, body := c.get("/bank?status=new")
	if code != 200 || !strings.Contains(body, "/bank/"+strconv.FormatInt(second, 10)+"/accept") || !strings.Contains(body, "Sonstige Einnahmen") {
		t.Fatal("Vorschlag für den Eingang fehlt in der Bankliste")
	}
	// app.js tauscht nach einer Aktion die Liste aus und findet die Zeile über data-tx
	if !strings.Contains(body, `<tr data-tx="`+strconv.FormatInt(second, 10)+`">`) {
		t.Fatal("Zeile ohne data-tx")
	}
	c.post("/bank/"+strconv.FormatInt(second, 10)+"/accept", nil)
	tx, _ := st.Transaction(second)
	if tx.ReceiptID == 0 {
		t.Fatal("Vorschlag für den Eingang nicht übernommen")
	}
	got, _ := st.Receipt(tx.ReceiptID)
	// 186,55 € brutto mit 19 %: 18655 / 1,19 = 15676,47 → 156,76 € netto, 29,79 € USt.
	if got.Kind != "income" || got.Category != "einnahme_sonstige" || got.GrossCents != 18655 || got.NetCents != 15676 ||
		got.TaxCents != 2979 || got.PaidAt != day(150) || got.Supplier != "Werbenetzwerk" || got.Source != "learned" {
		t.Fatalf("gelernte Einnahme: %+v", got)
	}

	// Dritter Eingang, aber eine offene Rechnung erwartet genau diesen Betrag: nicht automatisch
	if err := st.CreateCustomer(&store.Customer{Name: "Kunde B", Street: "Weg 2", Zip: "10115", City: "Berlin", Country: "DE"}); err != nil {
		t.Fatal(err)
	}
	if _, _, path := c.post("/invoices", url.Values{"customer_id": {"1"}, "item_desc": {"Beratung"}, "item_qty": {"1"},
		"item_unit": {"Std."}, "item_price": {"206,05"}, "item_rate": {"19"}}); path != "/invoices/1" {
		t.Fatalf("Rechnung: %s", path)
	}
	c.post("/invoices/1/finalize", nil)
	if fin, _ := st.Invoice(1); fin.FinalizedAt == "" || fin.GrossCents != 24520 { // 206,05 + 39,15 (19 %, 39,1495 → 39,15)
		t.Fatalf("Rechnungsbetrag: %d", fin.GrossCents)
	}
	third := importTx(t, st, day(100), 24520, payer, iban, "Werbenetzwerk Auszahlung")
	// zwei Beispiele, keins mit genau diesem Betrag: ohnehin nicht eindeutig; erst ein drittes Beispiel
	ex := importTx(t, st, day(110), 3100, payer, iban, "Werbenetzwerk Auszahlung")
	c.post("/bank/"+strconv.FormatInt(ex, 10)+"/accept", nil)
	c.post("/bank/process", nil)
	if tx, _ := st.Transaction(third); tx.ReceiptID != 0 || tx.InvoiceID != 0 {
		t.Fatal("Eingang über den Betrag einer offenen Rechnung wurde automatisch verbucht")
	}

	// Ohne passende offene Rechnung: drei eindeutige Beispiele → automatisch verbucht
	fourth := importTx(t, st, day(20), 9999, payer, iban, "Werbenetzwerk Auszahlung")
	c.post("/bank/process", nil)
	tx, _ = st.Transaction(fourth)
	if tx.ReceiptID == 0 {
		t.Fatal("eindeutiger Eingang wurde nicht automatisch verbucht")
	}
	if got, _ := st.Receipt(tx.ReceiptID); got.Kind != "income" || got.GrossCents != 9999 || got.Category != "einnahme_sonstige" {
		t.Fatalf("automatische Einnahme: %+v", got)
	}

	// Abbuchungen desselben Auftraggebers lernen nicht aus Eingängen
	out := importTx(t, st, day(5), -2572, payer, iban, "Rückbuchung")
	if _, body := c.get("/bank?status=new"); strings.Contains(body, "/bank/"+strconv.FormatInt(out, 10)+"/accept") {
		t.Fatal("Abbuchung bekommt einen Vorschlag aus Eingängen")
	}
}
