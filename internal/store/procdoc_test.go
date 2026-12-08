package store

import (
	"errors"
	"testing"
)

func TestProcDocVersions(t *testing.T) {
	st := invoiceStore(t, false)
	if _, err := st.LatestProcDoc(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("leer: %v", err)
	}
	var ve ValidationError
	if _, _, err := st.SaveProcDoc("admin", "07.12.2026", "{}", "Text"); !errors.As(err, &ve) {
		t.Errorf("ungültiges Datum: %v", err)
	}
	v1, ok, err := st.SaveProcDoc("admin", "2026-12-07", `{"a":1}`, "Text 1")
	if err != nil || !ok || v1.ID == 0 {
		t.Fatal(err)
	}
	// gleicher Text und gleiches Datum: keine neue Version
	if v, ok, _ := st.SaveProcDoc("admin", "2026-12-07", `{"a":1}`, "Text 1"); ok || v.ID != v1.ID {
		t.Error("doppelte Version angelegt")
	}
	v2, ok, _ := st.SaveProcDoc("admin", "2027-01-01", `{"a":2}`, "Text 2")
	if !ok || v2.ID == v1.ID {
		t.Fatal("neue Version fehlt")
	}
	if l, _ := st.LatestProcDoc(); l.ID != v2.ID || l.Document != "Text 2" {
		t.Errorf("neueste: %+v", l)
	}
	if vs, _ := st.ProcDocVersions(); len(vs) != 2 || vs[0].ID != v2.ID {
		t.Errorf("Versionen: %+v", vs)
	}
	// unveränderlich, auch direkt in der Datenbank
	if _, err := st.db.Exec("UPDATE procdoc_versions SET document = 'x' WHERE id = ?", v1.ID); err == nil {
		t.Error("Version geändert")
	}
	if _, err := st.db.Exec("DELETE FROM procdoc_versions WHERE id = ?", v1.ID); err == nil {
		t.Error("Version gelöscht")
	}
	if v, _ := st.ProcDoc(v1.ID); v.Document != "Text 1" {
		t.Error("alte Version verändert")
	}
	if _, err := st.ProcDocFacts(); err != nil {
		t.Errorf("Fakten: %v", err)
	}
}
