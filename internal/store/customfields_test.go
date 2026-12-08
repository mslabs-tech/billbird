package store

import (
	"strings"
	"testing"
)

func TestCustomFieldDefinitions(t *testing.T) {
	st := openTest(t)
	bestell := &CustomField{Entity: "customer", Label: "  Bestell-Nr. ", OnDocuments: true, Position: 2}
	if err := st.SaveCustomField(bestell); err != nil || bestell.Label != "Bestell-Nr." {
		t.Fatalf("anlegen: %v %q", err, bestell.Label)
	}
	for name, f := range map[string]*CustomField{
		"Bitte eine Bezeichnung": {Entity: "customer", Label: "  "},
		"zu lang":                {Entity: "customer", Label: strings.Repeat("x", MaxFieldLabel+1)},
		"Es gibt schon ein Feld": {Entity: "customer", Label: "bestell-nr."},
		"nur Kundenfelder":       {Entity: "supplier", Label: "Kundennr. dort", OnDocuments: true},
		"unbekannte Kontaktart":  {Entity: "artikel", Label: "X"},
		"Reihenfolge":            {Entity: "customer", Label: "Y", Position: 1000},
	} {
		if err := st.SaveCustomField(f); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// gleiche Bezeichnung bei Lieferanten erlaubt; 20 Zeichen passen genau
	if err := st.SaveCustomField(&CustomField{Entity: "supplier", Label: "Bestell-Nr."}); err != nil {
		t.Error(err)
	}
	if err := st.SaveCustomField(&CustomField{Entity: "customer", Label: strings.Repeat("ä", MaxFieldLabel)}); err != nil {
		t.Errorf("20 Umlaute: %v", err)
	}
	// höchstens drei Felder auf Dokumenten
	for _, l := range []string{"Projekt", "Kostenstelle"} {
		if err := st.SaveCustomField(&CustomField{Entity: "customer", Label: l, OnDocuments: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveCustomField(&CustomField{Entity: "customer", Label: "Viertes", OnDocuments: true}); err == nil || !strings.Contains(err.Error(), "höchstens 3") {
		t.Errorf("viertes Dokumentfeld: %v", err)
	}
	// Kontaktart bleibt beim Ändern
	edit := &CustomField{ID: bestell.ID, Entity: "supplier", Label: "Bestellnummer", OnDocuments: true, Position: 1}
	if err := st.SaveCustomField(edit); err != nil || edit.Entity != "customer" {
		t.Fatalf("ändern: %v %s", err, edit.Entity)
	}
	if f, _ := st.CustomField(bestell.ID); f.Label != "Bestellnummer" || f.Entity != "customer" || f.Position != 1 {
		t.Errorf("geändert: %+v", f)
	}
	if err := st.SaveCustomField(&CustomField{ID: 9999, Label: "X"}); err != ErrNotFound {
		t.Errorf("unbekanntes Feld: %v", err)
	}
}

// Werte: prüfen, speichern, leeren; Dokumentfelder als Schnappschuss in Rechnung und Angebot.
func TestCustomFieldValuesOnDocuments(t *testing.T) {
	st := invoiceStore(t, false)
	order := &CustomField{Entity: "customer", Label: "Bestellnr.", OnDocuments: true, Position: 2}
	proj := &CustomField{Entity: "customer", Label: "Projekt", OnDocuments: true, Position: 1}
	intern := &CustomField{Entity: "customer", Label: "Intern", Position: 0}
	for _, f := range []*CustomField{order, proj, intern} {
		if err := st.SaveCustomField(f); err != nil {
			t.Fatal(err)
		}
	}
	c := &Customer{Name: "Kunde GmbH", Street: "Weg 1", Zip: "54321", City: "Köln", Country: "DE"}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]map[int64]string{
		"weil das Feld auf Rechnungen": {order.ID: strings.Repeat("1", MaxDocFieldValue+1)},
		"höchstens 200 Zeichen":        {intern.ID: strings.Repeat("x", MaxFieldValue+1)},
		"ohne Zeilenumbruch":           {intern.ID: "a\nb"},
		"unbekanntes Feld":             {9999: "x"},
	} {
		if err := st.SaveFieldValues("customer", c.ID, v); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := st.SaveFieldValues("customer", c.ID, map[int64]string{order.ID: " PO-4711 ", proj.ID: "Relaunch", intern.ID: "nur intern"}); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Customer(c.ID)
	// Reihenfolge nach Position: Projekt (1) vor Bestellnr. (2); interne Felder nicht
	if got.DocFields != `[{"l":"Projekt","v":"Relaunch"},{"l":"Bestellnr.","v":"PO-4711"}]` {
		t.Fatalf("DocFields: %s", got.DocFields)
	}
	fv, _ := st.FieldValues("customer", c.ID)
	if len(fv) != 3 || fv[0].Label != "Intern" || fv[0].Value != "nur intern" {
		t.Errorf("FieldValues: %+v", fv)
	}
	// Kunde ohne Werte: keine Dokumentfelder
	c2 := &Customer{Name: "Ohne", Country: "DE"}
	st.CreateCustomer(c2)
	if g, _ := st.Customer(c2.ID); g.DocFields != "" {
		t.Errorf("ohne Werte: %q", g.DocFields)
	}

	// Rechnung übernimmt die Werte, Festschreiben sperrt sie
	inv := &Invoice{IssueDate: "2026-03-10", Items: []Item{{Description: "X", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900}}}
	inv.ApplyCustomer(got)
	if err := st.CreateDraft(inv); err != nil {
		t.Fatal(err)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if d := fin.DocFields(); len(d) != 2 || d[0] != (DocField{"Projekt", "Relaunch"}) || d[1] != (DocField{"Bestellnr.", "PO-4711"}) {
		t.Fatalf("Rechnung: %+v", d)
	}
	if _, err := st.db.Exec("UPDATE invoices SET cust_fields = '[]' WHERE id = ?", fin.ID); err == nil {
		t.Error("Trigger: cust_fields festgeschriebener Rechnung änderbar")
	}
	// Wert ändern und Feld löschen: festgeschriebene Rechnung bleibt
	st.SaveFieldValues("customer", c.ID, map[int64]string{order.ID: ""})
	if _, err := st.DeleteCustomField(proj.ID); err != nil {
		t.Fatal(err)
	}
	if g, _ := st.Customer(c.ID); g.DocFields != "" {
		t.Errorf("nach Löschen: %s", g.DocFields)
	}
	if again, _ := st.Invoice(fin.ID); len(again.DocFields()) != 2 {
		t.Error("Rechnung hat Felder verloren")
	}
	var n int
	st.db.QueryRow("SELECT COUNT(*) FROM custom_values WHERE field_id = ?", proj.ID).Scan(&n)
	if n != 0 {
		t.Errorf("Werte des gelöschten Felds: %d", n)
	}
	// Dokumentfeld einschalten geht nur, wenn vorhandene Werte passen
	st.SaveFieldValues("customer", c.ID, map[int64]string{intern.ID: strings.Repeat("y", 31)})
	intern.OnDocuments = true
	if err := st.SaveCustomField(intern); err == nil || !strings.Contains(err.Error(), "mehr als 30 Zeichen") {
		t.Errorf("lange Werte: %v", err)
	}

	// Angebot: Schnappschuss, Trigger, Übernahme in die Rechnung mit aktuellen Werten
	st.SaveFieldValues("customer", c.ID, map[int64]string{order.ID: "PO-9"})
	cur, _ := st.Customer(c.ID)
	q := &Quote{}
	q.ApplyCustomer(cur)
	q.IssueDate, q.Items = "2026-03-10", []Item{beratung}
	if err := st.SaveQuoteDraft(q); err != nil {
		t.Fatal(err)
	}
	iq, err := st.IssueQuote(q.ID, fakeQuotePDF)
	if err != nil || iq.CustFields != `[{"l":"Bestellnr.","v":"PO-9"}]` {
		t.Fatalf("Angebot: %v %s", err, iq.CustFields)
	}
	if _, err := st.db.Exec("UPDATE quotes SET cust_fields = '' WHERE id = ?", q.ID); err == nil {
		t.Error("Trigger: cust_fields ausgestellten Angebots änderbar")
	}
	st.SaveFieldValues("customer", c.ID, map[int64]string{order.ID: "PO-10"})
	st.SetQuoteStatus(q.ID, "accepted")
	fromQ, err := st.QuoteToInvoice(q.ID)
	if err != nil || fromQ.CustFields != `[{"l":"Bestellnr.","v":"PO-10"}]` {
		t.Errorf("Rechnung aus Angebot: %v %s", err, fromQ.CustFields)
	}
	// Storno übernimmt die Angaben der Rechnung
	sto, err := st.Cancel(fin.ID, fakeRender)
	if err != nil || sto.CustFields != fin.CustFields {
		t.Errorf("Storno: %v %s", err, sto.CustFields)
	}
}

func TestSupplierFieldValuesMergeDelete(t *testing.T) {
	st := openTest(t)
	nr := &CustomField{Entity: "supplier", Label: "Unsere Kundennr."}
	note := &CustomField{Entity: "supplier", Label: "Portal"}
	st.SaveCustomField(nr)
	st.SaveCustomField(note)
	a, b := &Supplier{Name: "Alt AG"}, &Supplier{Name: "Neu AG"}
	st.CreateSupplier(a)
	st.CreateSupplier(b)
	st.SaveFieldValues("supplier", a.ID, map[int64]string{nr.ID: "A-1", note.ID: "alt.example"})
	st.SaveFieldValues("supplier", b.ID, map[int64]string{nr.ID: "B-2"})
	if err := st.MergeSupplier(a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	fv, _ := st.FieldValues("supplier", b.ID)
	if fv[0].Value != "B-2" || fv[1].Value != "alt.example" {
		t.Errorf("zusammengeführt: %+v", fv)
	}
	var n int
	st.db.QueryRow("SELECT COUNT(*) FROM custom_values WHERE entity_id = ? AND field_id IN (?, ?)", a.ID, nr.ID, note.ID).Scan(&n)
	if n != 0 {
		t.Errorf("Werte des zusammengeführten Lieferanten: %d", n)
	}
	if err := st.DeleteSupplier(b.ID); err != nil {
		t.Fatal(err)
	}
	st.db.QueryRow("SELECT COUNT(*) FROM custom_values").Scan(&n)
	if n != 0 {
		t.Errorf("Werte nach Löschen: %d", n)
	}
}
