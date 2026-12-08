package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func count(t *testing.T, st *Store, table string) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBackupRestore(t *testing.T) {
	st := openTest(t)
	if err := st.CreateUser("chef", "hash"); err != nil {
		t.Fatal(err)
	}
	c := &Customer{Name: "Kunde A", Country: "DE"}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	r := &Receipt{Kind: "expense", Date: "2026-11-02", Supplier: "Hosting", Category: "software", NetCents: 999, GrossCents: 999}
	if err := st.SaveReceipt(r); err != nil {
		t.Fatal(err)
	}
	pdf := bytes.Repeat([]byte("%PDF-1.7 Belegdatei "), 2000)
	if _, err := st.db.Exec(`INSERT INTO receipt_files(receipt_id, name, mime, size, sha256, data, created_at)
		VALUES(?, 'beleg.pdf', 'application/pdf', ?, 'abc', ?, '2026-11-02T10:00:00Z')`, r.ID, len(pdf), pdf); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := st.WriteBackup(&buf); err != nil {
		t.Fatal(err)
	}
	if buf.Len() > len(pdf) {
		t.Errorf("Backup nicht gepackt: %d Bytes", buf.Len())
	}
	leftovers, _ := filepath.Glob(filepath.Join(st.Dir(), ".backup-*"))
	if len(leftovers) > 0 {
		t.Errorf("Zwischendateien bleiben liegen: %v", leftovers)
	}

	// danach geändert: wird durch das Einspielen verworfen
	if err := st.CreateCustomer(&Customer{Name: "Kunde B", Country: "DE"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec("DELETE FROM receipt_files"); err != nil {
		t.Fatal(err)
	}

	path, info, err := st.ReceiveBackup(bytes.NewReader(buf.Bytes()), 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if info.Customers != 1 || info.Receipts != 1 || info.ReceiptFiles != 1 || info.Users != 1 {
		t.Fatalf("Inhalt falsch erkannt: %+v", info)
	}
	if err := st.Restore(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, "customers"); n != 1 {
		t.Errorf("Kunden nach Wiederherstellung: %d", n)
	}
	var data []byte
	if err := st.db.QueryRow("SELECT data FROM receipt_files").Scan(&data); err != nil || !bytes.Equal(data, pdf) {
		t.Errorf("Belegdatei nicht wiederhergestellt: %v", err)
	}
	// Datenbank bleibt danach voll benutzbar
	if err := st.CreateCustomer(&Customer{Name: "Kunde C", Country: "DE"}); err != nil {
		t.Fatal(err)
	}
}

func TestReceiveBackupRejects(t *testing.T) {
	st := openTest(t)
	st.CreateUser("chef", "hash")
	gz := func(b []byte) []byte {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		w.Write(b)
		w.Close()
		return buf.Bytes()
	}
	var good bytes.Buffer
	if err := st.WriteBackup(&good); err != nil {
		t.Fatal(err)
	}

	// fremde SQLite-Datenbank
	other := filepath.Join(t.TempDir(), "other.db")
	db, _ := sql.Open("sqlite", other)
	db.Exec("CREATE TABLE x(a)")
	db.Close()
	otherBytes, _ := os.ReadFile(other)

	// Sicherung einer neueren Programmversion
	newer := filepath.Join(t.TempDir(), "newer.db")
	if err := st.Backup(newer); err != nil {
		t.Fatal(err)
	}
	db, _ = sql.Open("sqlite", newer)
	db.Exec("PRAGMA user_version = 999")
	db.Close()
	newerBytes, _ := os.ReadFile(newer)

	// ohne Benutzer
	empty := openTest(t)
	var noUser bytes.Buffer
	empty.WriteBackup(&noUser)

	cases := map[string]struct {
		data []byte
		want string
	}{
		"Text":           {[]byte("hallo welt, kein backup"), "kein Billbird-Backup"},
		"gzip mit Text":  {gz([]byte("hallo welt")), "kein Billbird-Backup"},
		"abgeschnitten":  {good.Bytes()[:good.Len()/2], "Backup lesen"},
		"fremde DB":      {otherBytes, "kein Billbird-Backup"},
		"neuere Version": {newerBytes, "neueren Billbird-Version"},
		"ohne Benutzer":  {noUser.Bytes(), "keinen Benutzer"},
	}
	for name, c := range cases {
		path, _, err := st.ReceiveBackup(bytes.NewReader(c.data), 1<<30)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Fehler %v, erwartet %q", name, err, c.want)
		}
		if path != "" {
			t.Errorf("%s: Zwischendatei nicht entfernt", name)
		}
	}
	if _, _, err := st.ReceiveBackup(bytes.NewReader(good.Bytes()), 1000); err == nil || !strings.Contains(err.Error(), "zu groß") {
		t.Errorf("Größenlimit greift nicht: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(st.Dir(), ".restore-*")); len(left) > 0 {
		t.Errorf("Zwischendateien bleiben liegen: %v", left)
	}
}
