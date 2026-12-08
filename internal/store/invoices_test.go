package store

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// Alle Erwartungswerte sind von Hand ausgerechnet (nicht mit derselben Formel wie der Code).

func fakeRender(inv *Invoice, seller Settings) ([]byte, []byte, error) {
	return []byte("%PDF " + inv.Number), []byte("<xml>" + inv.Number + "</xml>"), nil
}

func invoiceStore(t *testing.T, smallBusiness bool) *Store {
	t.Helper()
	st := openTest(t)
	set := DefaultSettings()
	set.CompanyName, set.Street, set.Zip, set.City = "Test GmbH", "Hauptstr. 1", "12345", "Musterstadt"
	set.TaxNumber, set.IBAN = "123/456/78901", "DE02120300000000202051"
	set.SmallBusiness = smallBusiness
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	return st
}

func draft(t *testing.T, st *Store, issue string, small bool, items ...Item) *Invoice {
	t.Helper()
	inv := &Invoice{CustName: "Kunde GmbH", CustStreet: "Weg 1", CustZip: "54321", CustCity: "Köln", CustCountry: "DE",
		IssueDate: issue, SmallBusiness: small, Items: items}
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	return inv
}

func TestInvoiceTotalsExact(t *testing.T) {
	st := invoiceStore(t, false)
	inv := draft(t, st, "2026-03-10", false,
		Item{Description: "Beratung", QtyMilli: 3000, PriceCents: 3333, RateBP: 1900}, // 3 × 33,33 = 99,99
		Item{Description: "Buch", QtyMilli: 1500, PriceCents: 33, RateBP: 700},        // 1,5 × 0,33 = 0,495 → 0,50
		Item{Description: "Porto", QtyMilli: 1000, PriceCents: 1000, RateBP: 0},       // 10,00
	)
	// Netto 99,99 + 0,50 + 10,00 = 110,49; USt 19 % auf 99,99 = 18,9981 → 19,00; 7 % auf 0,50 = 0,035 → 0,04
	if inv.NetCents != 11049 || inv.TaxCents != 1904 || inv.GrossCents != 12953 {
		t.Fatalf("Netto %d, Steuer %d, Brutto %d", inv.NetCents, inv.TaxCents, inv.GrossCents)
	}
	g := inv.TaxGroups()
	if len(g) != 3 || g[0].RateBP != 1900 || g[0].Base != 9999 || g[0].Tax != 1900 || g[1].RateBP != 700 || g[1].Base != 50 || g[1].Tax != 4 || g[2].Tax != 0 {
		t.Fatalf("Steuergruppen: %+v", g)
	}
	got, _ := st.Invoice(inv.ID)
	if got.NetCents != 11049 || got.TaxCents != 1904 || got.GrossCents != 12953 || got.Items[1].NetCents != 50 {
		t.Fatalf("gespeichert: %+v", got)
	}
}

// Die Steuer wird je Steuersatz auf die Nettosumme gerechnet, nicht je Position (EN 16931).
func TestInvoiceTaxPerRateNotPerLine(t *testing.T) {
	st := invoiceStore(t, false)
	inv := draft(t, st, "2026-03-10", false,
		Item{Description: "A", QtyMilli: 1000, PriceCents: 10, RateBP: 1900},
		Item{Description: "B", QtyMilli: 1000, PriceCents: 10, RateBP: 1900},
	)
	// je Position 0,019 → 0,00; auf die Summe 0,20 × 19 % = 0,038 → 0,04
	if inv.TaxCents != 4 || inv.GrossCents != 24 {
		t.Fatalf("Steuer %d, Brutto %d", inv.TaxCents, inv.GrossCents)
	}
}

func TestInvoiceSmallBusiness(t *testing.T) {
	st := invoiceStore(t, true)
	inv := draft(t, st, "2026-03-10", true, Item{Description: "Website", QtyMilli: 1000, PriceCents: 50000, RateBP: 1900})
	if inv.TaxCents != 0 || inv.GrossCents != 50000 || inv.Items[0].RateBP != 0 {
		t.Fatalf("Kleinunternehmer mit Steuer: %+v", inv)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil || fin.GrossCents != 50000 {
		t.Fatal(fin, err)
	}
	// Entwurf mit altem Steuerstatus darf nicht festgeschrieben werden
	old := draft(t, st, "2026-03-11", false, Item{Description: "X", QtyMilli: 1000, PriceCents: 100, RateBP: 1900})
	if _, err := st.Finalize(old.ID, fakeRender); err == nil || !strings.Contains(err.Error(), "Kleinunternehmer") {
		t.Fatalf("veralteter Entwurf festgeschrieben: %v", err)
	}
}

func TestInvoiceNumbersGapless(t *testing.T) {
	st := invoiceStore(t, false)
	item := Item{Description: "X", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}
	// Fehler beim Erzeugen der Dokumente: keine Nummer verbraucht
	a := draft(t, st, "2026-01-05", false, item)
	if _, err := st.Finalize(a.ID, func(*Invoice, Settings) ([]byte, []byte, error) { return nil, nil, errors.New("kaputt") }); err == nil {
		t.Fatal("Fehler erwartet")
	}
	if inv, _ := st.Invoice(a.ID); !inv.IsDraft() || inv.Number != "" {
		t.Fatal("Rechnung trotz Fehler festgeschrieben")
	}
	var nums []string
	for _, d := range []string{"2025-12-31", "2026-01-05", "2026-01-06", "2025-12-30"} {
		inv := draft(t, st, d, false, item)
		fin, err := st.Finalize(inv.ID, fakeRender)
		if err != nil {
			t.Fatal(err)
		}
		nums = append(nums, fin.Number)
	}
	fin, _ := st.Finalize(a.ID, fakeRender)
	nums = append(nums, fin.Number)
	want := []string{"RE-2025-0001", "RE-2026-0001", "RE-2026-0002", "RE-2025-0002", "RE-2026-0003"}
	if strings.Join(nums, ",") != strings.Join(want, ",") {
		t.Fatalf("Nummern %v, erwartet %v", nums, want)
	}
	if _, err := st.Finalize(a.ID, fakeRender); !errors.Is(err, ErrNotDraft) {
		t.Fatalf("doppelt festgeschrieben: %v", err)
	}
}

// Gleichzeitiges Festschreiben: jede Nummer genau einmal, ohne Lücke.
func TestInvoiceNumbersConcurrent(t *testing.T) {
	st := invoiceStore(t, false)
	const n = 20
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = draft(t, st, "2026-02-01", false, Item{Description: "X", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}).ID
	}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for _, id := range ids {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			if _, err := st.Finalize(id, fakeRender); err != nil {
				errs <- err
			}
		}(id)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		inv, _ := st.Invoice(id)
		seen[inv.Number] = true
	}
	for i := 1; i <= n; i++ {
		if num := "RE-2026-" + leftPad(i); !seen[num] {
			t.Errorf("Nummer %s fehlt", num)
		}
	}
}

func leftPad(i int) string {
	s := itoa(i)
	return strings.Repeat("0", 4-len(s)) + s
}

func TestInvoiceCancelExactNegative(t *testing.T) {
	st := invoiceStore(t, false)
	inv := draft(t, st, "2026-04-01", false,
		Item{Description: "A", QtyMilli: 1500, PriceCents: 33, RateBP: 700},
		Item{Description: "B", QtyMilli: 2333, PriceCents: 1999, RateBP: 1900}, // 46,63667 → 46,64
	)
	orig, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	// Netto 0,50 + 46,64 = 47,14; USt 0,035 → 0,04 und 8,8616 → 8,86
	if orig.NetCents != 4714 || orig.TaxCents != 890 || orig.GrossCents != 5604 {
		t.Fatalf("Original: %d/%d/%d", orig.NetCents, orig.TaxCents, orig.GrossCents)
	}
	if err := st.SetPaid(orig.ID, "2026-04-10"); err != nil {
		t.Fatal(err)
	}
	sto, err := st.Cancel(orig.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if sto.NetCents != -4714 || sto.TaxCents != -890 || sto.GrossCents != -5604 || sto.Kind != "cancellation" || sto.CancelsID != orig.ID {
		t.Fatalf("Storno: %+v", sto)
	}
	// Erstattung steht noch aus (§ 11 Abs. 2 EStG: zählt erst beim Abfluss)
	if sto.PaidAt != "" || sto.Status != "open" || !sto.RefundPending() {
		t.Fatalf("Storno einer bezahlten Rechnung: paid=%q status=%s", sto.PaidAt, sto.Status)
	}
	o, _ := st.Invoice(orig.ID)
	if o.Status != "cancelled" || o.CancelledByID != sto.ID {
		t.Fatalf("Original: %s", o.Status)
	}
	if _, err := st.Cancel(orig.ID, fakeRender); err == nil {
		t.Fatal("doppelt storniert")
	}
	if _, err := st.Cancel(sto.ID, fakeRender); err == nil {
		t.Fatal("Storno storniert")
	}
	if err := st.SetPaid(orig.ID, ""); err == nil {
		t.Fatal("Zahlstatus einer stornierten Rechnung geändert")
	}
	// Storno einer offenen Rechnung: weder Original noch Storno sind Zahlungen
	open := draft(t, st, "2026-04-02", false, Item{Description: "C", QtyMilli: 1000, PriceCents: 1000, RateBP: 1900})
	st.Finalize(open.ID, fakeRender)
	sto2, err := st.Cancel(open.ID, fakeRender)
	if err != nil || sto2.PaidAt != "" {
		t.Fatalf("Storno einer offenen Rechnung: %+v %v", sto2, err)
	}
}

// GoBD: festgeschriebene Rechnungen sind in der Datenbank selbst unveränderlich.
func TestInvoiceImmutable(t *testing.T) {
	st := invoiceStore(t, false)
	inv := draft(t, st, "2026-05-01", false, Item{Description: "A", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900})
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"UPDATE invoices SET net_cents = 1 WHERE id = ?",
		"UPDATE invoices SET gross_cents = 1 WHERE id = ?",
		"UPDATE invoices SET number = 'X' WHERE id = ?",
		"UPDATE invoices SET cust_name = 'X' WHERE id = ?",
		"UPDATE invoices SET issue_date = '2020-01-01' WHERE id = ?",
		"UPDATE invoices SET pdf = x'00' WHERE id = ?",
		"UPDATE invoices SET xml = x'00' WHERE id = ?",
		"UPDATE invoices SET finalized_at = NULL WHERE id = ?",
		"UPDATE invoices SET discount_bp = 1000 WHERE id = ?",
		"UPDATE invoice_items SET discount_bp = 1000 WHERE invoice_id = ?",
		"DELETE FROM invoices WHERE id = ?",
		"UPDATE invoice_items SET unit_price_cents = 1 WHERE invoice_id = ?",
		"DELETE FROM invoice_items WHERE invoice_id = ?",
		"INSERT INTO invoice_items(invoice_id, pos, description, quantity_milli, unit, unit_price_cents, tax_rate_bp, net_cents) VALUES(?, 9, 'x', 1000, '', 1, 0, 1)",
	} {
		if _, err := st.db.Exec(q, fin.ID); err == nil {
			t.Errorf("erlaubt: %s", q)
		}
	}
	if err := st.UpdateDraft(fin); !errors.Is(err, ErrNotDraft) {
		t.Errorf("UpdateDraft: %v", err)
	}
	if err := st.DeleteDraft(fin.ID); err == nil {
		t.Error("festgeschriebene Rechnung gelöscht")
	}
	// erlaubt: Zahlstatus und Kategorie
	if err := st.SetPaid(fin.ID, "2026-05-03"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetInvoiceCategory(fin.ID, PosRevenue); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Invoice(fin.ID)
	pdf, xml, _ := st.Documents(fin.ID)
	if got.GrossCents != 11900 || string(pdf) != "%PDF "+fin.Number || string(xml) != "<xml>"+fin.Number+"</xml>" {
		t.Fatal("Rechnung oder Dokumente verändert")
	}
}

func TestInvoiceValidate(t *testing.T) {
	ok := Item{Description: "A", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}
	cases := map[string]Invoice{
		"Menge 0":             {Items: []Item{{Description: "A", QtyMilli: 0, PriceCents: 100}}},
		"Menge zu groß":       {Items: []Item{{Description: "A", QtyMilli: MaxQtyMilli + 1, PriceCents: 1}}},
		"Preis zu groß":       {Items: []Item{{Description: "A", QtyMilli: 1000, PriceCents: MaxPriceCents + 1}}},
		"Summe zu groß":       {Items: []Item{{Description: "A", QtyMilli: MaxQtyMilli, PriceCents: MaxPriceCents}, {Description: "B", QtyMilli: MaxQtyMilli, PriceCents: MaxPriceCents}}},
		"Steuersatz negativ":  {Items: []Item{{Description: "A", QtyMilli: 1000, PriceCents: 1, RateBP: -1}}},
		"Steuersatz > 100 %":  {Items: []Item{{Description: "A", QtyMilli: 1000, PriceCents: 1, RateBP: 10001}}},
		"ohne Beschreibung":   {Items: []Item{{Description: " ", QtyMilli: 1000, PriceCents: 1}}},
		"negativer Betrag":    {Items: []Item{{Description: "Rabatt", QtyMilli: 1000, PriceCents: -100}}},
		"Datum ungültig":      {IssueDate: "2026-02-30", Items: []Item{ok}},
		"Leistung verkehrt":   {ServiceFrom: "2026-03-02", ServiceTo: "2026-03-01", Items: []Item{ok}},
		"fällig vor Datum":    {IssueDate: "2026-03-02", DueDate: "2026-03-01", Items: []Item{ok}},
		"zu viele Positionen": {Items: make([]Item, MaxItems+1)},
	}
	for name, inv := range cases {
		err := inv.Validate()
		if err == nil || !errors.As(err, new(ValidationError)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// erlaubt: Rabattzeile, solange die Summe nicht negativ ist; Storno negativ
	good := Invoice{Items: []Item{ok, {Description: "Rabatt", QtyMilli: 1000, PriceCents: -50}}}
	if err := good.Validate(); err != nil {
		t.Error(err)
	}
	sto := Invoice{Kind: "cancellation", Items: []Item{{Description: "A", QtyMilli: -1000, PriceCents: 100}}}
	if err := sto.Validate(); err != nil {
		t.Error(err)
	}
	// Grenzwerte rechnen ohne Überlauf: 1 Mio. × 10 Mio. € = 10 Bio. € > Grenze, aber 1 Mio. × 1.000 € passt
	big := Invoice{Items: []Item{{Description: "A", QtyMilli: MaxQtyMilli, PriceCents: 100_000, RateBP: 1900}}}
	if err := big.Validate(); err != nil {
		t.Fatal(err)
	}
	big.Recalc()
	if big.NetCents != 100_000_000_000 || big.TaxCents != 19_000_000_000 || big.GrossCents != 119_000_000_000 {
		t.Fatalf("große Rechnung: %d/%d/%d", big.NetCents, big.TaxCents, big.GrossCents)
	}
}

// § 14 Abs. 4 Nr. 1 UStG: vollständige Anschrift des Empfängers; ohne Anschrift nur
// Kleinbetragsrechnungen bis 250 € brutto (§ 33 UStDV).
func TestInvoiceRecipientAddress(t *testing.T) {
	st := invoiceStore(t, false)
	mk := func(price int64) *Invoice {
		inv := &Invoice{CustName: "Laufkundschaft", IssueDate: "2026-03-10",
			Items: []Item{{Description: "Leistung", QtyMilli: 1000, PriceCents: price, RateBP: 1900}}}
		if err := st.CreateDraft(inv); err != nil {
			t.Fatal(err)
		}
		return inv
	}
	// 210,08 + 19 % = 39,9152 → 39,92; brutto genau 250,00 → Kleinbetrag, erlaubt
	if inv := mk(21008); inv.GrossCents != 25000 {
		t.Fatalf("brutto %d", inv.GrossCents)
	} else if _, err := st.Finalize(inv.ID, fakeRender); err != nil {
		t.Errorf("250,00 € ohne Anschrift abgelehnt: %v", err)
	}
	// 210,09 → brutto 250,01 → Anschrift nötig
	inv := mk(21009)
	if inv.GrossCents != 25001 {
		t.Fatalf("brutto %d", inv.GrossCents)
	}
	var ve ValidationError
	if _, err := st.Finalize(inv.ID, fakeRender); !errors.As(err, &ve) {
		t.Fatalf("250,01 € ohne Anschrift festgeschrieben: %v", err)
	}
	inv.CustStreet, inv.CustZip, inv.CustCity = "Weg 1", "54321", "Köln"
	if err := st.UpdateDraft(inv); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Finalize(inv.ID, fakeRender); err != nil {
		t.Errorf("mit Anschrift abgelehnt: %v", err)
	}
}

// Bruttopreise: Bruttosumme bleibt centgenau, Steuer je Satz herausgerechnet.
func TestInvoicePricesGross(t *testing.T) {
	st := invoiceStore(t, false)
	inv := &Invoice{CustName: "Kunde", CustStreet: "Weg 1", CustZip: "12345", CustCity: "Ort", IssueDate: "2026-03-10", PricesGross: true,
		Items: []Item{{Description: "Abo", QtyMilli: 1000, PriceCents: 11905, RateBP: 1900}, {Description: "Buch", QtyMilli: 2000, PriceCents: 1070, RateBP: 700}}}
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	// 19 %: 119,05 → Steuer 19,01, netto 100,04; 7 %: 21,40 → Steuer 1,40, netto 20,00
	if inv.NetCents != 12004 || inv.TaxCents != 2041 || inv.GrossCents != 14045 || inv.Items[0].NetCents != 10004 || inv.Items[1].NetCents != 2000 {
		t.Fatalf("Summen %d/%d/%d, Zeilen %d/%d", inv.NetCents, inv.TaxCents, inv.GrossCents, inv.Items[0].NetCents, inv.Items[1].NetCents)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := st.Invoice(fin.ID)
	if !got.PricesGross || got.GrossCents != 14045 || got.Items[0].LineAmount() != 11905 || got.Items[1].LineAmount() != 2140 {
		t.Fatalf("gespeichert: %+v", got)
	}
	if _, err := st.db.Exec("UPDATE invoices SET prices_gross = 0 WHERE id = ?", fin.ID); err == nil {
		t.Error("prices_gross nach dem Festschreiben geändert")
	}
	sto, err := st.Cancel(fin.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if !sto.PricesGross || sto.NetCents != -12004 || sto.TaxCents != -2041 || sto.GrossCents != -14045 {
		t.Errorf("Storno %d/%d/%d", sto.NetCents, sto.TaxCents, sto.GrossCents)
	}
}
