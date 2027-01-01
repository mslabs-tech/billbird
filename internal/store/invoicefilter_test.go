package store

import (
	"sort"
	"strings"
	"testing"
)

func TestSearchAmount(t *testing.T) {
	for q, want := range map[string]int64{"319,00": 31900, "1.234,56": 123456, "6,38 €": 638, "-6,38": 638, " 0,5 ": 50} {
		if got, ok := searchAmount(q); !ok || got != want {
			t.Errorf("%q: %d %v", q, got, ok)
		}
	}
	for _, q := range []string{"2026", "42", "0,00", "abc,", "RE-2026,1", "1,234", ""} {
		if got, ok := searchAmount(q); ok {
			t.Errorf("%q als Betrag erkannt: %d", q, got)
		}
	}
}

func TestInvoiceFilter(t *testing.T) {
	st := invoiceStore(t, false)
	alpha := &Customer{Name: "Alpha GmbH", Street: "Weg 1", Zip: "10115", City: "Berlin"}
	beta := &Customer{Name: "Beta_Werk 100% AG", Street: "Weg 2", Zip: "10115", City: "Berlin"}
	st.CreateCustomer(alpha)
	st.CreateCustomer(beta)
	mk := func(c *Customer, date, subject, desc string, price int64) *Invoice {
		inv := &Invoice{CustomerID: c.ID, IssueDate: date, Subject: subject,
			Items: []Item{{Description: desc, QtyMilli: 1000, PriceCents: price, RateBP: 1900}}}
		inv.ApplyCustomer(c)
		if err := st.CreateDraft(inv); err != nil {
			t.Fatal(err)
		}
		if date == "" {
			return inv
		}
		fin, err := st.Finalize(inv.ID, fakeRender)
		if err != nil {
			t.Fatal(err)
		}
		return fin
	}
	// 268,07 netto + 19 % (50,93) = 319,00 brutto; 100,00 + 19,00 = 119,00
	// Jahre weit in der Vergangenheit: Das Storno trägt das heutige Datum und darf in keinen der Zeiträume fallen.
	a1 := mk(alpha, "2019-12-30", "Website-Relaunch", "Konzeption", 26807)
	b1 := mk(beta, "2020-01-02", "Wartung", "Wartung 50% Rabatt", 10000)
	draft := mk(alpha, "", "", "Hosting", 1000)
	if a1.Number != "RE-2019-0001" || a1.GrossCents != 31900 || b1.Number != "RE-2020-0001" || b1.GrossCents != 11900 {
		t.Fatalf("Testdaten: %s %d %s %d", a1.Number, a1.GrossCents, b1.Number, b1.GrossCents)
	}
	sto, err := st.Cancel(a1.ID, fakeRender)
	if err != nil || sto.GrossCents != -31900 {
		t.Fatalf("Storno: %v %d", err, sto.GrossCents)
	}

	ids := func(f InvoiceFilter) string {
		list, err := st.Invoices(f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, i := range list {
			switch i.ID {
			case a1.ID:
				out = append(out, "a1")
			case b1.ID:
				out = append(out, "b1")
			case draft.ID:
				out = append(out, "entwurf")
			case sto.ID:
				out = append(out, "storno")
			}
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	for name, c := range map[string]struct {
		f    InvoiceFilter
		want string
	}{
		"alles":                    {InvoiceFilter{}, "a1,b1,entwurf,storno"},
		"Nummer":                   {InvoiceFilter{Q: "RE-2020"}, "b1"},
		"Kunde ohne Groß/klein":    {InvoiceFilter{Q: "alpha"}, "a1,entwurf,storno"},
		"Kundennummer":             {InvoiceFilter{Q: beta.Number}, "b1"},
		"Betreff":                  {InvoiceFilter{Q: "relaunch", Kind: "invoice"}, "a1"},
		"Position":                 {InvoiceFilter{Q: "hosting"}, "entwurf"},
		"Betrag findet Storno mit": {InvoiceFilter{Q: "319,00"}, "a1,storno"},
		"negativer Betrag":         {InvoiceFilter{Q: "-319,00 €"}, "a1,storno"},
		"Betrag 119":               {InvoiceFilter{Q: "119,00"}, "b1"},
		"Prozent wörtlich":         {InvoiceFilter{Q: "%"}, "b1"},
		"Unterstrich wörtlich":     {InvoiceFilter{Q: "a_W"}, "b1"},
		"Unterstrich kein Joker":   {InvoiceFilter{Q: "Alph_"}, ""},
		"Leerzeichen getrimmt":     {InvoiceFilter{Q: "  Wartung  "}, "b1"},
		"nichts":                   {InvoiceFilter{Q: "gibtsnicht"}, ""},
		"Kunde":                    {InvoiceFilter{CustomerID: beta.ID}, "b1"},
		"Zeitraum Jahreswechsel":   {InvoiceFilter{From: "2019-12-30", To: "2020-01-02", Kind: "invoice"}, "a1,b1"},
		"von einschließlich":       {InvoiceFilter{From: "2020-01-02", Kind: "invoice"}, "b1"},
		"bis einschließlich":       {InvoiceFilter{To: "2019-12-30", Kind: "invoice"}, "a1"},
		"Zeitraum ohne Entwurf":    {InvoiceFilter{To: "2099-12-31", CustomerID: alpha.ID, Kind: "invoice"}, "a1"},
		"Jahr":                     {InvoiceFilter{Year: "2020"}, "b1"},
		"kombiniert":               {InvoiceFilter{Q: "alpha", Status: "cancelled"}, "a1"},
		"Entwürfe":                 {InvoiceFilter{Status: "draft", Q: "alpha"}, "entwurf"},
	} {
		if got := ids(c.f); got != c.want {
			t.Errorf("%s: %q, erwartet %q", name, got, c.want)
		}
	}
}
