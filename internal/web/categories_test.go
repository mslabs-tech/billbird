package web

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"billbird/internal/bank"
	"billbird/internal/store"
)

func TestCategoriesLearningReports(t *testing.T) {
	st, c := setup(t)
	login(t, c)

	// Kategorie in den Einstellungen anlegen
	if code, body := c.get("/settings/categories"); code != 200 || !strings.Contains(body, "Umsatzerlöse") {
		t.Fatalf("Kategorien-Seite: %d", code)
	}
	c.post("/settings/categories", url.Values{"label": {"Webhosting"}, "kind": {"expense"}, "position": {"software"}})
	var hosting store.Category
	for _, cat := range mustCats(t, st) {
		if cat.Label == "Webhosting" {
			hosting = cat
		}
	}
	if hosting.Key == "" || hosting.PosKey != "software" {
		t.Fatalf("Kategorie nicht angelegt: %+v", hosting)
	}
	c.post("/settings/categories", url.Values{"label": {"Kunden-Projekte"}, "kind": {"income"}, "position": {"erloese"}})

	// Zwei frühere Webhoster-Abbuchungen, als Webhosting verbucht
	now := time.Now()
	day := func(d int) string { return now.AddDate(0, 0, -d).Format("2006-01-02") }
	const iban = "DE12500105170648489890"
	for _, d := range []int{70, 40} {
		id := importTx(t, st, day(d), -999, "WEBHOSTER AG", iban, "Vertrag Hosting")
		r := &store.Receipt{Kind: "expense", Date: day(d), Supplier: "Webhoster", Description: "Hosting", Category: hosting.Key,
			NetCents: 999, GrossCents: 999, PaidAt: day(d)}
		if err := st.SaveReceipt(r); err != nil {
			t.Fatal(err)
		}
		if err := st.LinkTransactionReceipt(id, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	// Neue Abbuchung mit gleichem Betrag → automatisch verbucht
	newID := importTx(t, st, day(10), -999, "Webhoster AG Berlin", iban, "Rechnung 12345")
	if _, body, _ := c.post("/bank/process", nil); strings.Contains(body, "Fehler") {
		t.Fatal(body)
	}
	tx, _ := st.Transaction(newID)
	if tx.ReceiptID == 0 {
		t.Fatal("Buchung wurde nicht automatisch zugeordnet")
	}
	rc, _ := st.Receipt(tx.ReceiptID)
	if rc.Category != hosting.Key || rc.Source != "learned" || rc.PaidAt == "" {
		t.Fatalf("gelernter Beleg: %+v", rc)
	}

	// Ein einzelnes früheres Beispiel reicht nicht zum automatischen Verbuchen:
	// nur Vorschlag in der Bankliste, per Knopf übernehmen
	hid := importTx(t, st, day(60), -450, "Hetzner Online GmbH", "", "Server")
	hr := &store.Receipt{Kind: "expense", Date: day(60), Supplier: "Hetzner", Category: hosting.Key, NetCents: 450, GrossCents: 450, PaidAt: day(60)}
	if err := st.SaveReceipt(hr); err != nil {
		t.Fatal(err)
	}
	st.LinkTransactionReceipt(hid, hr.ID)
	otherID := importTx(t, st, day(5), -620, "HETZNER ONLINE", "", "Server")
	c.post("/bank/process", nil)
	if tx, _ := st.Transaction(otherID); tx.ReceiptID != 0 {
		t.Fatal("unsicherer Vorschlag wurde automatisch verbucht")
	}
	if code, body := c.get("/bank?status=new"); code != 200 || !strings.Contains(body, "Webhosting") {
		t.Fatal("Vorschlag fehlt in der Bankliste")
	}
	c.post("/bank/"+strconv.FormatInt(otherID, 10)+"/accept", nil)
	if tx, _ := st.Transaction(otherID); tx.ReceiptID == 0 {
		t.Fatal("Vorschlag nicht übernommen")
	}

	// Rechnung: festschreiben, bezahlen, danach Kategorie ändern (erlaubt)
	if err := st.CreateCustomer(&store.Customer{Name: "Kunde A", Street: "Weg 1", Zip: "10115", City: "Berlin", Country: "DE"}); err != nil {
		t.Fatal(err)
	}
	_, _, path := c.post("/invoices", url.Values{"customer_id": {"1"}, "item_desc": {"Website"}, "item_qty": {"1"},
		"item_unit": {"pauschal"}, "item_price": {"500"}, "item_rate": {"19"}})
	if path != "/invoices/1" {
		t.Fatalf("Rechnung: %s", path)
	}
	c.post("/invoices/1/finalize", nil)
	c.post("/invoices/1/paid", url.Values{"paid": {"1"}, "paid_at": {day(3)}})
	var projects string
	for _, cat := range mustCats(t, st) {
		if cat.Label == "Kunden-Projekte" {
			projects = cat.Key
		}
	}
	c.post("/invoices/1/category", url.Values{"category": {projects}})
	if inv, _ := st.Invoice(1); inv.Category != projects || inv.FinalizedAt == "" {
		t.Fatalf("Kategorie der festgeschriebenen Rechnung: %+v", inv.Category)
	}

	// EÜR in beiden Ansichten; kurz nach dem Jahreswechsel liegen Hosting und Rechnung in verschiedenen Jahren
	for _, x := range []struct{ date, label string }{{day(5), "Webhosting"}, {day(3), "Kunden-Projekte"}} {
		year := x.date[:4]
		if code, body := c.get("/reports/euer?jahr=" + year); code != 200 || strings.Contains(body, x.label) {
			t.Fatalf("EÜR für das Finanzamt zeigt Kategorie %s", x.label)
		}
		if code, body := c.get("/reports/euer?ansicht=detail&jahr=" + year); code != 200 || !strings.Contains(body, x.label) {
			t.Fatalf("ausführliche EÜR ohne Kategorie %s", x.label)
		}
		if _, body := c.get("/reports/euer.csv?ansicht=detail&jahr=" + year); !strings.Contains(body, x.label+";") {
			t.Fatalf("EÜR-CSV ohne Kategorie %s", x.label)
		}
	}

	// Auswertungen in allen Zeiträumen
	for _, z := range []string{"", "vorjahr", "12m", "quartal", "vorquartal", "monat", "vormonat", "y2022", "frei&von=2026-01-01&bis=2026-01-31", "frei&von=kaputt"} {
		code, body := c.get("/reports?z=" + z)
		if code != 200 || !strings.Contains(body, "<svg class=\"viz") {
			t.Fatalf("Auswertungen z=%s: %d", z, code)
		}
	}
	if _, body := c.get("/reports?z=12m"); !strings.Contains(body, "Webhosting") || !strings.Contains(body, "Kunde A") {
		t.Fatal("Auswertung ohne Kategorie oder Kunde")
	}
	if code, body := c.get("/reports/kategorie?k=" + hosting.Key + "&z=12m"); code != 200 || !strings.Contains(body, "Webhoster") {
		t.Fatalf("Kategorie-Auswertung: %d", code)
	}
	if code, _ := c.get("/reports/kategorie?k=gibtsnicht"); code != 404 {
		t.Fatalf("unbekannte Kategorie: %d", code)
	}
}

func mustCats(t *testing.T, st *store.Store) []store.Category {
	t.Helper()
	list, err := st.CategoryList()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func importTx(t *testing.T, st *store.Store, date string, cents int64, name, iban, purpose string) int64 {
	t.Helper()
	txs := []bank.Transaction{{BookingDate: date, AmountCents: cents, Counterparty: name, IBAN: iban, Purpose: purpose, Currency: "EUR"}}
	bank.AssignKeys(txs, "")
	if _, _, err := st.ImportTransactions(txs); err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, tx := range mustTxs(t, st) {
		if tx.BookingDate == date && tx.AmountCents == cents && tx.ID > id {
			id = tx.ID
		}
	}
	return id
}

func mustTxs(t *testing.T, st *store.Store) []store.BankTx {
	list, err := st.Transactions("", 0, 5000)
	if err != nil {
		t.Fatal(err)
	}
	return list
}
