package store

import (
	"strings"
	"testing"
)

// Rabatte werden gespeichert, festgeschrieben, storniert und aus Angeboten übernommen.
// Werte von Hand: 3 × 99,99 = 299,97 − 10 % (30,00) = 269,97; 5 % auf alles = 13,4985 → 13,50;
// Basis 256,47; 19 % = 48,7293 → 48,73; brutto 305,20.
func TestInvoiceDiscount(t *testing.T) {
	st := invoiceStore(t, false)
	inv := &Invoice{CustName: "Kunde GmbH", CustStreet: "Weg 1", CustZip: "54321", CustCity: "Köln", CustCountry: "DE",
		IssueDate: "2026-12-07", DiscountBP: 500,
		Items: []Item{{Description: "Konzeption", QtyMilli: 3000, PriceCents: 9999, RateBP: 1900, DiscountBP: 1000}}}
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Invoice(inv.ID)
	if got.DiscountBP != 500 || got.Items[0].DiscountBP != 1000 || got.Items[0].NetCents != 26997 ||
		got.NetCents != 25647 || got.TaxCents != 4873 || got.GrossCents != 30520 {
		t.Fatalf("gespeichert: %+v", got)
	}
	// Grenzen
	for name, f := range map[string]func(*Invoice){
		"Position > 100 %": func(i *Invoice) { i.Items[0].DiscountBP = 10001 },
		"Position negativ": func(i *Invoice) { i.Items[0].DiscountBP = -1 },
		"Gesamt > 100 %":   func(i *Invoice) { i.DiscountBP = 10001 },
		"Gesamt negativ":   func(i *Invoice) { i.DiscountBP = -100 },
	} {
		bad, _ := st.Invoice(inv.ID)
		f(bad)
		if err := st.UpdateDraft(bad); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// auch die Datenbank lehnt ungültige Werte ab
	if _, err := st.db.Exec("UPDATE invoices SET discount_bp = 20000 WHERE id = ?", inv.ID); err == nil {
		t.Error("CHECK fehlt")
	}

	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	sto, err := st.Cancel(fin.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	sto, _ = st.Invoice(sto.ID)
	if sto.DiscountBP != 500 || sto.Items[0].DiscountBP != 1000 || sto.NetCents != -25647 || sto.TaxCents != -4873 || sto.GrossCents != -30520 {
		t.Errorf("Storno: %+v", sto)
	}
}

func TestQuoteDiscountToInvoice(t *testing.T) {
	st := invoiceStore(t, false)
	q := &Quote{ValidUntil: "2026-12-31"}
	q.CustName, q.CustStreet, q.CustZip, q.CustCity, q.CustCountry = "Kunde GmbH", "Weg 1", "54321", "Köln", "DE"
	q.IssueDate, q.DiscountBP = "2026-12-07", 500
	q.Items = []Item{{Description: "Konzeption", QtyMilli: 3000, PriceCents: 9999, RateBP: 1900, DiscountBP: 1000}}
	if err := st.SaveQuoteDraft(q); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Quote(q.ID); got.DiscountBP != 500 || got.Items[0].DiscountBP != 1000 || got.GrossCents != 30520 {
		t.Fatalf("Angebot: %+v", got)
	}
	q.Items[0].DiscountBP = 10001
	if err := st.SaveQuoteDraft(q); !isValidation(err) || !strings.Contains(err.Error(), "Rabatt") {
		t.Errorf("Angebot mit 100,01 %%: %v", err)
	}
	if _, err := st.IssueQuote(q.ID, fakeQuotePDF); err != nil {
		t.Fatal(err)
	}
	inv, err := st.QuoteToInvoice(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	inv, _ = st.Invoice(inv.ID)
	if inv.DiscountBP != 500 || inv.Items[0].DiscountBP != 1000 || inv.GrossCents != 30520 {
		t.Errorf("Rechnung aus Angebot: %+v", inv)
	}
}

func TestRecurringDiscount(t *testing.T) {
	st := invoiceStore(t, false)
	c := &Customer{Name: "Kunde GmbH"}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	r := &Recurring{Name: "Wartung", Active: true, CustomerID: c.ID, IntervalMonths: 1, NextDate: "2027-01-01", Period: "none",
		DiscountBP: 250, Items: []Item{{Description: "Wartung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900, DiscountBP: 1000}}}
	if err := st.SaveRecurring(r); err != nil {
		t.Fatal(err)
	}
	got, err := st.Recurring(r.ID)
	if err != nil || got.DiscountBP != 250 || got.Items[0].DiscountBP != 1000 {
		t.Fatalf("Vorlage: %v %+v", err, got)
	}
	got.DiscountBP = 10001
	if err := st.SaveRecurring(got); err == nil {
		t.Error("Vorlage mit 100,01 %")
	}
}

// Vorlagen werden beim Speichern wie Rechnungen geprüft: Was später keine gültige Rechnung ergäbe, wird gleich
// abgelehnt statt beim monatlichen Lauf still zu scheitern.
func TestRecurringValidatesItems(t *testing.T) {
	st := invoiceStore(t, false)
	c := &Customer{Name: "Kunde GmbH"}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	for name, it := range map[string]Item{
		"Menge 0":       {Description: "A", QtyMilli: 0, PriceCents: 100, RateBP: 1900},
		"Preis zu groß": {Description: "A", QtyMilli: 1000, PriceCents: MaxPriceCents + 1, RateBP: 1900},
		"Menge zu groß": {Description: "A", QtyMilli: MaxQtyMilli + 1, PriceCents: 1, RateBP: 1900},
		"negativ":       {Description: "A", QtyMilli: 1000, PriceCents: -100, RateBP: 1900},
		"Steuersatz":    {Description: "A", QtyMilli: 1000, PriceCents: 100, RateBP: 10001},
		"ohne Leistung": {Description: " ", QtyMilli: 1000, PriceCents: 100, RateBP: 1900},
	} {
		r := &Recurring{Name: "Wartung", Active: true, CustomerID: c.ID, IntervalMonths: 1, NextDate: "2027-01-01", Period: "none",
			Items: []Item{it}}
		if err := st.SaveRecurring(r); err == nil {
			t.Errorf("%s: gespeichert", name)
		}
	}
	// Gutschrift-Position in einer insgesamt positiven Vorlage ist in Ordnung
	r := &Recurring{Name: "Wartung", Active: true, CustomerID: c.ID, IntervalMonths: 1, NextDate: "2027-01-01", Period: "none",
		Items: []Item{{Description: "Wartung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900}, {Description: "Treuerabatt", QtyMilli: 1000, PriceCents: -1000, RateBP: 1900}}}
	if err := st.SaveRecurring(r); err != nil {
		t.Errorf("gültige Vorlage: %v", err)
	}
}
