package store

import (
	"testing"
	"time"
)

func TestRecordVersion(t *testing.T) {
	s := openTest(t)
	if v, err := s.Versions(); err != nil || len(v) != 0 {
		t.Fatalf("leere Datenbank: %+v, %v", v, err)
	}
	// Entwicklungsstände werden nicht eingetragen
	for _, v := range []string{"", "dev"} {
		if err := s.RecordVersion(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordVersion("0.1.0"); err != nil {
		t.Fatal(err)
	}
	first, _ := s.Versions()
	if len(first) != 1 || first[0].Version != "0.1.0" {
		t.Fatalf("%+v", first)
	}
	if _, err := time.Parse(time.RFC3339, first[0].FirstStartedAt); err != nil {
		t.Fatalf("Zeitpunkt %q: %v", first[0].FirstStartedAt, err)
	}
	// Neustart derselben Version: erster Zeitpunkt bleibt
	if err := s.RecordVersion("0.1.0"); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordVersion("0.2.0"); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Versions()
	if len(all) != 2 || all[0] != first[0] || all[1].Version != "0.2.0" {
		t.Fatalf("%+v", all)
	}
	// unveränderlich (GoBD: Wechsel des Programms nachvollziehbar)
	if _, err := s.db.Exec("UPDATE app_versions SET first_started_at = '2000-01-01T00:00:00Z'"); err == nil {
		t.Error("Ändern muss scheitern")
	}
	if _, err := s.db.Exec("DELETE FROM app_versions"); err == nil {
		t.Error("Löschen muss scheitern")
	}
}
