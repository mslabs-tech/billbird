package store

import (
	"strings"
	"testing"
)

func TestPersons(t *testing.T) {
	st := openTest(t)
	c := &Customer{Name: "Muster AG", City: "Köln"}
	st.CreateCustomer(c)
	for name, p := range map[string]*Person{
		"Bitte einen Namen":       {Entity: "customer", EntityID: c.ID, Name: " "},
		"ist ungültig":            {Entity: "customer", EntityID: c.ID, Name: "A", Email: "kein-at"},
		"braucht der Ansprechpar": {Entity: "customer", EntityID: c.ID, Name: "A", CopyDocs: true},
		"unbekannte Kontaktart":   {Entity: "x", EntityID: c.ID, Name: "A"},
		"nur bei Kunden":          {Entity: "supplier", EntityID: 1, Name: "A", Email: "a@example.com", CopyDocs: true},
	} {
		if err := st.SavePerson(p); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := st.SavePerson(&Person{Entity: "customer", EntityID: 999, Name: "A"}); err != ErrNotFound {
		t.Errorf("unbekannter Kunde: %v", err)
	}
	buch := &Person{Entity: "customer", EntityID: c.ID, Name: "Erika Beispiel", Role: "Buchhaltung", Email: "buchhaltung@muster.example", CopyDocs: true}
	if err := st.SavePerson(buch); err != nil {
		t.Fatal(err)
	}
	st.SavePerson(&Person{Entity: "customer", EntityID: c.ID, Name: "Anna Einkauf", Email: "einkauf@muster.example"})
	st.SavePerson(&Person{Entity: "customer", EntityID: c.ID, Name: "Chef", Phone: "+49 221 0000"})
	list, _ := st.Persons("customer", c.ID)
	if len(list) != 3 || list[0].Name != "Anna Einkauf" {
		t.Errorf("Liste: %+v", list)
	}
	if got := st.CopyEmails(c.ID); len(got) != 1 || got[0] != "buchhaltung@muster.example" {
		t.Errorf("Kopie: %v", got)
	}
	// Suche über Ansprechpartner (Name, Funktion, E-Mail)
	for _, q := range []string{"Erika", "buchhaltung", "einkauf@"} {
		if cs, _ := st.Customers(false, q); len(cs) != 1 {
			t.Errorf("Kundenliste %q: %d", q, len(cs))
		}
		if r, _ := st.Search(q); len(r.Customers) != 1 {
			t.Errorf("Schnellsuche %q: %d", q, len(r.Customers))
		}
	}
	// ändern: anderer Kontakt über die ID nicht erreichbar
	buch.Role, buch.EntityID = "Finanzen", 999
	if err := st.SavePerson(buch); err != ErrNotFound {
		t.Errorf("fremder Kontakt: %v", err)
	}
	buch.EntityID = c.ID
	if err := st.SavePerson(buch); err != nil {
		t.Fatal(err)
	}
	if p, _ := st.Person(buch.ID); p.Role != "Finanzen" {
		t.Error("nicht geändert")
	}
	if _, err := st.DeletePerson(buch.ID); err != nil || len(st.CopyEmails(c.ID)) != 0 {
		t.Errorf("löschen: %v", err)
	}
	// Lieferanten: Zusammenführen nimmt Ansprechpartner mit, Löschen entfernt sie
	a := &Supplier{Name: "Druckerei A"}
	b := &Supplier{Name: "Druckerei B"}
	st.CreateSupplier(a)
	st.CreateSupplier(b)
	st.SavePerson(&Person{Entity: "supplier", EntityID: a.ID, Name: "Vertrieb A"})
	if ss, _ := st.Suppliers(true, "Vertrieb", 0); len(ss) != 1 || ss[0].ID != a.ID {
		t.Errorf("Lieferantensuche: %+v", ss)
	}
	if err := st.MergeSupplier(a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Persons("supplier", b.ID); len(l) != 1 {
		t.Error("nicht mitgenommen")
	}
	if err := st.DeleteSupplier(b.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	st.db.QueryRow("SELECT COUNT(*) FROM contact_persons WHERE entity = 'supplier'").Scan(&n)
	if n != 0 {
		t.Error("Ansprechpartner nach Löschen übrig")
	}
}
