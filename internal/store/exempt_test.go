package store

import (
	"strings"
	"testing"
)

func TestTaxExemption(t *testing.T) {
	st := invoiceStore(t, false)
	c := &Customer{Name: "Praxis Kunde", Street: "Weg 1", Zip: "10115", City: "Berlin"}
	st.CreateCustomer(c)
	draft := func(code, note string, items ...Item) *Invoice {
		inv := &Invoice{CustomerID: c.ID, IssueDate: "2026-12-07", TaxExemptCode: code, TaxExemptNote: note, Items: items}
		inv.ApplyCustomer(c)
		if err := st.CreateDraft(inv); err != nil {
			t.Fatal(err)
		}
		return inv
	}
	zero := Item{Description: "Heilbehandlung", QtyMilli: 1000, PriceCents: 5000, RateBP: 0}
	std := Item{Description: "Kosmetik", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900}

	// ohne Grund: nicht festschreibbar, keine Nummer verbraucht
	d := draft("", "", zero)
	if _, err := st.Finalize(d.ID, fakeRender); !isValidation(err) || !strings.Contains(err.Error(), "§ 14 Abs. 4 Satz 1 Nr. 8 UStG") {
		t.Fatalf("ohne Grund: %v", err)
	}
	// Grund nachtragen: Text aus der Liste
	d.TaxExemptCode = "4-14"
	if err := st.UpdateDraft(d); err != nil {
		t.Fatal(err)
	}
	fin, err := st.Finalize(d.ID, fakeRender)
	if err != nil || fin.Number != "RE-2026-0001" || fin.TaxExemptNote != "Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a UStG." ||
		fin.ExemptCategory() != "E" {
		t.Fatalf("mit Grund: %v %+v", err, fin)
	}
	// unveränderlich
	if _, err := st.db.Exec("UPDATE invoices SET tax_exempt_note = 'x' WHERE id = ?", fin.ID); err == nil {
		t.Error("Hinweis nach dem Festschreiben geändert")
	}
	if _, err := st.db.Exec("UPDATE invoices SET tax_exempt_code = '' WHERE id = ?", fin.ID); err == nil {
		t.Error("Grund nach dem Festschreiben geändert")
	}
	// Storno übernimmt den Hinweis
	sto, err := st.Cancel(fin.ID, fakeRender)
	if err != nil || sto.TaxExemptCode != "4-14" || sto.TaxExemptNote != fin.TaxExemptNote || sto.GrossCents != -5000 {
		t.Errorf("Storno: %v %+v", err, sto)
	}

	// gemischt: 100,00 + 19 % = 119,00 und 50,00 steuerfrei → netto 150,00, USt 19,00, brutto 169,00
	m := draft("other", "  Steuerfrei nach § 4 Nr. 14 UStG (eigener Text)  ", std, zero)
	fin, err = st.Finalize(m.ID, fakeRender)
	if err != nil || fin.NetCents != 15000 || fin.TaxCents != 1900 || fin.GrossCents != 16900 || fin.TaxExemptNote != "Steuerfrei nach § 4 Nr. 14 UStG (eigener Text)" {
		t.Errorf("gemischt: %v %+v", err, fin)
	}
	// Grund ohne 0-%-Position: entfällt beim Festschreiben
	o := draft("4-14", "", std)
	if fin, err = st.Finalize(o.ID, fakeRender); err != nil || fin.TaxExemptCode != "" || fin.TaxExemptNote != "" {
		t.Errorf("ohne 0 %%: %v %q", err, fin.TaxExemptNote)
	}
	// Nullsatz
	z := draft("12-3", "", Item{Description: "PV-Anlage", QtyMilli: 1000, PriceCents: 900000, RateBP: 0})
	if fin, err = st.Finalize(z.ID, fakeRender); err != nil || fin.ExemptCategory() != "Z" || fin.GrossCents != 900000 {
		t.Errorf("Nullsatz: %v %+v", err, fin)
	}

	// ungültig
	for name, inv := range map[string]*Invoice{
		"Code unbekannt":    {TaxExemptCode: "4-99"},
		"anderer ohne Text": {TaxExemptCode: "other", TaxExemptNote: "   "},
		"Text zu lang":      {TaxExemptCode: "other", TaxExemptNote: strings.Repeat("ä", 301)},
	} {
		inv.CustName, inv.Items = "x", []Item{zero}
		if err := st.CreateDraft(inv); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := st.CreateDraft(&Invoice{CustName: "x", TaxExemptCode: "other", TaxExemptNote: strings.Repeat("ä", 300), Items: []Item{zero}}); err != nil {
		t.Errorf("300 Zeichen: %v", err)
	}

	// Kleinunternehmer: kein Grund nötig, ein gesetzter entfällt
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	k := &Invoice{CustomerID: c.ID, CustName: c.Name, CustStreet: "Weg 1", CustZip: "10115", CustCity: "Berlin", IssueDate: "2026-12-07",
		SmallBusiness: true, TaxExemptCode: "4-14", Items: []Item{zero}}
	st.CreateDraft(k)
	if fin, err = st.Finalize(k.ID, fakeRender); err != nil || fin.TaxExemptNote != "" {
		t.Errorf("Kleinunternehmer: %v %q", err, fin.TaxExemptNote)
	}
}
