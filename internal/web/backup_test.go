package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"billbird/internal/store"
)

func TestBackupDownloadRestore(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	if err := st.CreateCustomer(&store.Customer{Name: "Kunde aus dem Backup", Country: "DE"}); err != nil {
		t.Fatal(err)
	}
	if code, body := c.get("/backup"); code != 200 || !strings.Contains(body, "Backup herunterladen") {
		t.Fatalf("Backup-Seite: %d", code)
	}
	code, body, _ := c.post("/backup/download", nil)
	if code != 200 {
		t.Fatalf("Download: %d %s", code, body)
	}
	zr, err := gzip.NewReader(strings.NewReader(body))
	if err != nil {
		t.Fatalf("Download ist kein gzip: %v", err)
	}
	raw, _ := io.ReadAll(zr)
	if !bytes.HasPrefix(raw, []byte("SQLite format 3")) {
		t.Fatal("Download enthält keine SQLite-Datenbank")
	}
	backup := []byte(body)

	// danach geändert
	if err := st.CreateCustomer(&store.Customer{Name: "Später angelegt", Country: "DE"}); err != nil {
		t.Fatal(err)
	}
	customers := func() int {
		list, err := st.Customers(false, "")
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}

	files := map[string][]byte{"backup.db.gz": backup}
	ok := url.Values{"password": {"ein-sehr-sicheres-passwort"}, "confirm": {"1"}}

	// falsches Passwort, fehlende Bestätigung, kaputte Datei: nichts passiert
	if _, body, _ := c.multipart("/backup/restore", url.Values{"password": {"falsch"}, "confirm": {"1"}}, files); !strings.Contains(body, "Passwort ist falsch") {
		t.Error("falsches Passwort nicht abgelehnt")
	}
	if _, body, _ := c.multipart("/backup/restore", url.Values{"password": ok["password"]}, files); !strings.Contains(body, "Bitte bestätigen") {
		t.Error("fehlende Bestätigung nicht abgelehnt")
	}
	if _, body, _ := c.multipart("/backup/restore", ok, map[string][]byte{"x.db.gz": []byte("kaputt")}); !strings.Contains(body, "kein Billbird-Backup") {
		t.Error("kaputte Datei nicht abgelehnt")
	}
	saved := c.csrf
	c.csrf = "falsch"
	if code, _, _ := c.multipart("/backup/restore", ok, files); code != 403 {
		t.Errorf("ohne gültiges CSRF-Token: %d", code)
	}
	c.csrf = saved
	if n := customers(); n != 2 {
		t.Fatalf("abgelehnte Versuche haben Daten verändert: %d Kunden", n)
	}

	code, body, _ = c.multipart("/backup/restore", ok, files)
	if code != 200 || !strings.Contains(body, "Backup eingespielt") {
		t.Fatalf("Einspielen: %d %s", code, body)
	}
	if n := customers(); n != 1 {
		t.Errorf("nach dem Einspielen %d Kunden, erwartet 1", n)
	}
	safety, _ := filepath.Glob(filepath.Join(st.Dir(), "backups", "vor-wiederherstellung-*.db.gz"))
	if len(safety) != 1 {
		t.Fatalf("Sicherung des vorherigen Stands fehlt: %v", safety)
	}
	if left, _ := filepath.Glob(filepath.Join(st.Dir(), ".*.db")); len(left) > 0 {
		t.Errorf("Zwischendateien bleiben liegen: %v", left)
	}
	// abgemeldet; nach neuer Anmeldung lässt sich die Sicherheitskopie laden
	if _, body := c.get("/"); !strings.Contains(body, `action="/login"`) {
		t.Error("nach dem Einspielen weiterhin angemeldet")
	}
	login(t, c)
	if code, body := c.get("/backup/files/" + filepath.Base(safety[0])); code != 200 || !strings.HasPrefix(body, "\x1f\x8b") {
		t.Errorf("Sicherheitskopie nicht abrufbar: %d", code)
	}
	if code, _ := c.get("/backup/files/..%2Ftest.db"); code != 404 {
		t.Errorf("Pfad außerhalb von backups/ abrufbar: %d", code)
	}
	if _, err := os.Stat(safety[0]); err != nil {
		t.Fatal(err)
	}
}
