package store

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"billbird/internal/bank"
)

func TestSearch(t *testing.T) {
	st := invoiceStore(t, false)
	alpha := &Customer{Name: "Alpha GmbH", Street: "Weg 1", Zip: "50667", City: "Köln", Email: "einkauf@alpha.example"}
	st.CreateCustomer(alpha)
	st.CreateCustomer(&Customer{Name: "Archiv AG", Archived: true})

	// 268,07 + 19 % = 319,00
	inv := &Invoice{CustomerID: alpha.ID, IssueDate: "2026-11-10", Subject: "Website",
		Items: []Item{{Description: "Konzeption Webdesign", QtyMilli: 1000, PriceCents: 26807, RateBP: 1900}}}
	inv.ApplyCustomer(alpha)
	st.CreateDraft(inv)
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil || fin.GrossCents != 31900 {
		t.Fatalf("Rechnung: %v %d", err, fin.GrossCents)
	}
	// Angebot 100,00 + 19 % = 119,00
	q := &Quote{ValidUntil: "2026-12-31"}
	q.CustomerID, q.CustName, q.IssueDate = alpha.ID, "Alpha GmbH", "2026-11-01"
	q.Items = []Item{{Description: "Wartung", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900}}
	st.SaveQuoteDraft(q)
	if _, err := st.IssueQuote(q.ID, fakeQuotePDF); err != nil {
		t.Fatal(err)
	}
	r := &Receipt{Kind: "expense", Date: "2026-11-03", Supplier: "Hosting AG", Description: "Server November", Category: "software",
		NetCents: 1000, TaxCents: 190, GrossCents: 1190}
	if err := st.SaveReceipt(r); err != nil {
		t.Fatal(err)
	}
	txs := []bank.Transaction{
		{BookingDate: "2026-11-12", ValueDate: "2026-11-12", AmountCents: 31900, Currency: "EUR", Counterparty: "Alpha GmbH", IBAN: "DE02120300000000202051", Purpose: "RE-2026-0001 danke"},
		{BookingDate: "2026-11-04", ValueDate: "2026-11-04", AmountCents: -1190, Currency: "EUR", Counterparty: "Hosting AG", IBAN: "DE89370400440532013000", Purpose: "Kundennr 4711"},
	}
	bank.AssignKeys(txs, "")
	if _, _, err := st.ImportTransactions(txs); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveArticle(&Article{Number: "A-100", Name: "Webdesign Stunde", PriceCents: 8000, RateBP: 1900, Unit: "Std."}); err != nil {
		t.Fatal(err)
	}

	sum := func(q string) string {
		res, err := st.Search(q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range res.Customers {
			out = append(out, "K:"+c.Name)
		}
		for _, i := range res.Invoices {
			out = append(out, "R:"+i.Number)
		}
		for _, x := range res.Quotes {
			out = append(out, "A:"+x.CustName)
		}
		for _, x := range res.Receipts {
			out = append(out, "B:"+x.Supplier)
		}
		for _, x := range res.Transactions {
			out = append(out, fmt.Sprintf("T:%d", x.AmountCents))
		}
		for _, x := range res.Articles {
			out = append(out, "Art:"+x.Number)
		}
		sort.Strings(out)
		if len(out) != res.Total() {
			t.Errorf("Total %d ≠ %d", res.Total(), len(out))
		}
		return strings.Join(out, " ")
	}
	for q, want := range map[string]string{
		"alpha":        "A:Alpha GmbH K:Alpha GmbH R:RE-2026-0001 T:31900",
		"319,00":       "R:RE-2026-0001 T:31900",
		"11,90 €":      "B:Hosting AG T:-1190",
		"-11,90":       "B:Hosting AG T:-1190",
		"119,00":       "A:Alpha GmbH",
		"DE02 1203":    "T:31900",
		"webdesign":    "Art:A-100 R:RE-2026-0001",
		"wartung":      "A:Alpha GmbH",
		"november":     "B:Hosting AG",
		"archiv":       "K:Archiv AG",
		"köln":         "K:Alpha GmbH",
		"4711":         "T:-1190",
		"%":            "",
		"":             "",
		"gibtsnicht":   "",
		"RE-2026-0001": "R:RE-2026-0001 T:31900",
	} {
		if got := sum(q); got != want {
			t.Errorf("%q: %q, erwartet %q", q, got, want)
		}
	}

	// höchstens SearchLimit je Bereich, More zeigt weitere an
	for n := 1; n <= SearchLimit+2; n++ {
		st.CreateCustomer(&Customer{Name: fmt.Sprintf("Muster %02d", n)})
	}
	res, _ := st.Search("muster")
	if len(res.Customers) != SearchLimit || !res.More["customers"] || res.More["invoices"] {
		t.Errorf("Begrenzung: %d %v", len(res.Customers), res.More)
	}
	res, _ = st.Search("Muster 01")
	if len(res.Customers) != 1 || res.More["customers"] {
		t.Errorf("genau: %d %v", len(res.Customers), res.More)
	}
}
