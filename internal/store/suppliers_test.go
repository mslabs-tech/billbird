package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func expense(supplier string, gross int64) *Receipt {
	return &Receipt{Kind: "expense", Date: "2026-11-03", Supplier: supplier, Category: "software", NetCents: gross, GrossCents: gross}
}

// Bestehende Belege werden bei der Migration einem Lieferanten je Schreibweise (ohne Groß/klein) zugeordnet.
func TestSupplierMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "erp.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	// Stand direkt vor der Lieferanten-Migration
	last := -1
	for i, m := range migrations {
		if strings.Contains(m, "CREATE TABLE supplier_aliases") {
			last = i
		}
	}
	if last < 0 {
		t.Fatal("Lieferanten-Migration nicht gefunden")
	}
	for i := 0; i < last; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatalf("Version %d: %v", i+1, err)
		}
	}
	db.Exec(fmt.Sprintf("PRAGMA user_version = %d", last))
	ins := func(no, kind, supplier, vat string) {
		if _, err := db.Exec(`INSERT INTO receipts(number, kind, receipt_date, supplier, supplier_vat_id, category, created_at, updated_at)
			VALUES(?,?,?,?,?,'software','x','x')`, no, kind, "2026-01-01", supplier, vat); err != nil {
			t.Fatal(err)
		}
	}
	ins("B-1", "expense", "Hosting AG", "")
	ins("B-2", "expense", " hosting ag ", "DE123456789")
	ins("B-3", "expense", "Papier GmbH", "")
	ins("B-4", "expense", "", "")
	ins("E-1", "income", "Kunde Bar", "")
	db.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	list, _ := st.Suppliers(true, "", 0)
	if len(list) != 2 || list[0].Name != "Hosting AG" || list[0].Number != "L-00001" || list[0].ReceiptCount != 2 || list[0].VatID != "DE123456789" ||
		list[1].Name != "Papier GmbH" || list[1].Number != "L-00002" || list[1].ReceiptCount != 1 {
		t.Fatalf("übernommen: %+v", list)
	}
	var unlinked int
	st.db.QueryRow("SELECT COUNT(*) FROM receipts WHERE supplier_id IS NULL").Scan(&unlinked)
	if unlinked != 2 { // ohne Namen und Einnahme
		t.Errorf("ohne Lieferant: %d", unlinked)
	}
	// Zähler läuft weiter
	x := &Supplier{Name: "Neu KG"}
	if err := st.CreateSupplier(x); err != nil || x.Number != "L-00003" {
		t.Errorf("nächste Nummer: %v %s", err, x.Number)
	}
}

func TestSuppliers(t *testing.T) {
	st := openTest(t)
	// Beleg legt Lieferanten an, USt-IdNr. und IBAN aus dem Beleg
	r1 := expense("Hosting AG", 1190)
	r1.SupplierVatID, r1.SupplierIBAN = "DE 123456789", "DE89 3704 0044 0532 0130 00"
	if err := st.SaveReceipt(r1); err != nil {
		t.Fatal(err)
	}
	if r1.SupplierID == 0 || !r1.SupplierCreated {
		t.Fatalf("nicht angelegt: %+v", r1)
	}
	h, _ := st.Supplier(r1.SupplierID)
	if h.Number != "L-00001" || h.Name != "Hosting AG" || h.VatID != "DE123456789" || h.IBAN != "DE89370400440532013000" {
		t.Errorf("Lieferant: %+v", h)
	}
	// andere Schreibweise (Groß/klein, Leerzeichen) → derselbe Lieferant; ungültige IBAN wird nicht übernommen
	r2 := expense("  HOSTING ag ", 2380)
	r2.SupplierIBAN = "DE00123"
	st.SaveReceipt(r2)
	if r2.SupplierID != h.ID || r2.SupplierCreated || r2.Supplier != "HOSTING ag" {
		t.Errorf("zweiter Beleg: %+v", r2)
	}
	// Summen am Lieferanten: 11,90 + 23,80 = 35,70
	h, _ = st.Supplier(h.ID)
	if h.ReceiptCount != 2 || h.GrossCents != 3570 || h.IBAN != "DE89370400440532013000" {
		t.Errorf("Summen: %+v", h)
	}
	// Einnahmen und Belege ohne Namen: kein Lieferant
	inc := &Receipt{Kind: "income", Date: "2026-11-03", Supplier: "Kunde Bar", Category: "einnahme_sonstige", NetCents: 100, GrossCents: 100}
	if err := st.SaveReceipt(inc); err != nil || inc.SupplierID != 0 {
		t.Errorf("Einnahme: %v %d", err, inc.SupplierID)
	}
	empty := expense("", 100)
	if err := st.SaveReceipt(empty); err == nil && empty.SupplierID != 0 {
		t.Errorf("ohne Namen verknüpft")
	}

	// Umbenennen: Belege behalten ihren Text und die Verknüpfung, auch beim erneuten Speichern
	h.Name = "Hosting Aktiengesellschaft"
	if err := st.UpdateSupplier(h); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Receipt(r1.ID)
	got.Description = "geändert"
	if err := st.SaveReceipt(got); err != nil || got.SupplierID != h.ID || got.Supplier != "Hosting AG" {
		t.Errorf("nach Umbenennen: %v %+v", err, got)
	}
	if l, _ := st.Suppliers(true, "", 0); len(l) != 1 {
		t.Errorf("Umbenennen legte Lieferanten an: %d", len(l))
	}
	// Beleg auf anderen Namen ändern → anderer Lieferant
	got.Supplier = "Papier GmbH"
	st.SaveReceipt(got)
	if got.SupplierID == h.ID || !got.SupplierCreated {
		t.Errorf("Namenswechsel: %+v", got)
	}
	papier := got.SupplierID

	// Name doppelt (ohne Groß/klein) wird abgelehnt
	if err := st.CreateSupplier(&Supplier{Name: "papier gmbh"}); !isValidation(err) {
		t.Errorf("doppelt: %v", err)
	}
	for name, bad := range map[string]Supplier{
		"ohne Name":   {Name: "  "},
		"IBAN falsch": {Name: "x1", IBAN: "DE89370400440532013001"},
		"Land falsch": {Name: "x2", Country: "DEU"},
	} {
		b := bad
		if err := st.CreateSupplier(&b); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Zusammenführen: Papier GmbH → Hosting; Name wird Alias, leere Angaben ergänzt
	p, _ := st.Supplier(papier)
	p.Email, p.City = "info@papier.example", "Köln"
	st.UpdateSupplier(p)
	if err := st.MergeSupplier(papier, papier); !isValidation(err) {
		t.Errorf("mit sich selbst: %v", err)
	}
	if err := st.MergeSupplier(papier, h.ID); err != nil {
		t.Fatal(err)
	}
	h, _ = st.Supplier(h.ID)
	if h.ReceiptCount != 2 || h.Email != "info@papier.example" || h.City != "Köln" || len(h.Aliases) != 1 || h.Aliases[0] != "Papier GmbH" {
		t.Errorf("zusammengeführt: %+v", h)
	}
	if _, err := st.Supplier(papier); err != ErrNotFound {
		t.Errorf("Quelle noch da: %v", err)
	}
	// neuer Beleg mit dem Alias landet beim Ziel; Alias ist als Name belegt
	r3 := expense("PAPIER GMBH", 500)
	st.SaveReceipt(r3)
	if r3.SupplierID != h.ID || r3.SupplierCreated {
		t.Errorf("Alias: %+v", r3)
	}
	if err := st.CreateSupplier(&Supplier{Name: "Papier GmbH"}); !isValidation(err) {
		t.Errorf("Alias als Name: %v", err)
	}
	// Suche über Alias und IBAN mit Leerzeichen
	if l, _ := st.Suppliers(false, "papier", 0); len(l) != 1 || l[0].ID != h.ID {
		t.Errorf("Suche Alias: %+v", l)
	}
	if l, _ := st.Suppliers(false, "DE89 3704", 0); len(l) != 1 {
		t.Errorf("Suche IBAN: %+v", l)
	}
	// Alias entfernen → nächster Beleg legt wieder einen eigenen Lieferanten an
	st.DeleteSupplierAlias(h.ID, "papier gmbh")
	r4 := expense("Papier GmbH", 500)
	st.SaveReceipt(r4)
	if r4.SupplierID == h.ID || !r4.SupplierCreated {
		t.Errorf("nach Alias entfernen: %+v", r4)
	}

	// Löschen nur ohne Belege
	if err := st.DeleteSupplier(h.ID); !isValidation(err) {
		t.Errorf("mit Belegen gelöscht: %v", err)
	}
	st.DeleteReceipt(r4.ID)
	if err := st.DeleteSupplier(r4.SupplierID); err != nil {
		t.Errorf("ohne Belege: %v", err)
	}
	// archivierte nicht in Vorschlägen und Standardliste
	h.Archived = true
	st.UpdateSupplier(h)
	if names, _ := st.SupplierNames(); len(names) != 0 {
		t.Errorf("Vorschläge: %v", names)
	}
	if l, _ := st.Suppliers(false, "", 0); len(l) != 0 {
		t.Errorf("archiviert in Liste")
	}
	// Belege je Lieferant
	if l, _ := st.Receipts(ReceiptFilter{SupplierID: h.ID, Limit: -1}); len(l) != 3 {
		t.Errorf("Belege je Lieferant: %d", len(l))
	}
}
