package store

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
)

// Ein Backup ist die komplette Datenbank (alle Stammdaten, Rechnungen mit ihren
// festgeschriebenen PDF/XML, Belegdateien, Bankumsätze, Benutzer), kompakt
// umkopiert per VACUUM INTO und mit gzip gepackt. Es lässt sich auch ohne Billbird
// öffnen: gunzip datei.db.gz && sqlite3 datei.db

var sqliteMagic = []byte("SQLite format 3\x00")

// BackupInfo beschreibt den Inhalt einer Sicherung.
type BackupInfo struct {
	SchemaVersion int
	Users         int
	Customers     int
	Invoices      int
	Receipts      int
	ReceiptFiles  int
	BankTx        int
	Bytes         int64 // Größe der (entpackten) Datenbank
}

// Dir ist das Datenverzeichnis (Ort der Datenbank).
func (s *Store) Dir() string { return filepath.Dir(s.path) }

// Backup schreibt eine konsistente Kopie der Datenbank (auch im laufenden Betrieb).
// Endet dest auf .gz, wird sie gepackt.
func (s *Store) Backup(dest string) error {
	if filepath.Ext(dest) != ".gz" {
		_, err := s.db.Exec("VACUUM INTO ?", dest)
		return err
	}
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := s.WriteBackup(f); err != nil {
		f.Close()
		os.Remove(dest)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(dest)
		return err
	}
	return f.Close()
}

// WriteBackup schreibt eine gepackte Sicherung nach w. Die Zwischenkopie liegt
// im Datenverzeichnis (nicht in /tmp: dort ist im Container oft kein Platz).
func (s *Store) WriteBackup(w io.Writer) error {
	tmp, err := s.tempPath("backup")
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if _, err := s.db.Exec("VACUUM INTO ?", tmp); err != nil {
		return fmt.Errorf("Kopie der Datenbank: %w", err)
	}
	src, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer src.Close()
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	zw.Name = "erp.db"
	zw.Comment = "Billbird backup"
	zw.ModTime = time.Now()
	if _, err := io.Copy(zw, src); err != nil {
		return err
	}
	return zw.Close()
}

// ReceiveBackup entpackt eine hochgeladene Sicherung (.db.gz oder .db) in eine
// temporäre Datei im Datenverzeichnis und prüft sie. Der Aufrufer löscht die Datei.
func (s *Store) ReceiveBackup(r io.Reader, maxBytes int64) (path string, info BackupInfo, err error) {
	tmp, err := s.tempPath("restore")
	if err != nil {
		return "", info, err
	}
	defer func() {
		if err != nil {
			os.Remove(tmp)
			path = ""
		}
	}()
	br := bufio.NewReader(r)
	head, _ := br.Peek(len(sqliteMagic))
	var src io.Reader = br
	switch {
	case len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		zr, zerr := gzip.NewReader(br)
		if zerr != nil {
			return "", info, errors.New("Die Datei ist kein gültiges Backup (gzip beschädigt).")
		}
		defer zr.Close()
		src = zr
	case bytes.Equal(head, sqliteMagic):
	default:
		return "", info, errors.New("Die Datei ist kein Billbird-Backup.")
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", info, err
	}
	n, cerr := io.Copy(f, io.LimitReader(src, maxBytes+1))
	if err = f.Close(); cerr != nil {
		err = cerr
	}
	if err != nil {
		return "", info, fmt.Errorf("Backup lesen: %w", err)
	}
	if n > maxBytes {
		return "", info, errors.New("Das Backup ist zu groß.")
	}
	info, err = CheckBackup(tmp)
	return tmp, info, err
}

// CheckBackup öffnet eine entpackte Sicherung nur lesend und prüft, ob sie
// unversehrt ist und zu dieser Programmversion passt.
func CheckBackup(path string) (BackupInfo, error) {
	var info BackupInfo
	f, err := os.Open(path)
	if err != nil {
		return info, err
	}
	head := make([]byte, len(sqliteMagic))
	_, err = io.ReadFull(f, head)
	st, _ := f.Stat()
	f.Close()
	if err != nil || !bytes.Equal(head, sqliteMagic) {
		return info, errors.New("Die Datei ist kein Billbird-Backup.")
	}
	info.Bytes = st.Size()
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(path)+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		return info, err
	}
	defer db.Close()
	var check string
	if err := db.QueryRow("PRAGMA integrity_check(1)").Scan(&check); err != nil || check != "ok" {
		return info, errors.New("Das Backup ist beschädigt (Integritätsprüfung fehlgeschlagen).")
	}
	if err := db.QueryRow("PRAGMA user_version").Scan(&info.SchemaVersion); err != nil {
		return info, err
	}
	switch {
	case info.SchemaVersion < 1:
		return info, errors.New("Die Datei ist kein Billbird-Backup.")
	case info.SchemaVersion > len(migrations):
		return info, fmt.Errorf("Das Backup stammt von einer neueren Billbird-Version (Schema %d, dieses Programm kennt %d). Bitte zuerst Billbird aktualisieren.", info.SchemaVersion, len(migrations))
	}
	counts := []struct {
		dst   *int
		table string
	}{{&info.Users, "users"}, {&info.Customers, "customers"}, {&info.Invoices, "invoices"},
		{&info.Receipts, "receipts"}, {&info.ReceiptFiles, "receipt_files"}, {&info.BankTx, "bank_transactions"}}
	for _, c := range counts {
		var exists int
		db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", c.table).Scan(&exists)
		if exists == 0 {
			if c.table == "users" || c.table == "invoices" {
				return info, errors.New("Die Datei ist kein Billbird-Backup.")
			}
			continue // Tabelle aus späterer Version, wird bei der Migration angelegt
		}
		if err := db.QueryRow("SELECT COUNT(*) FROM " + c.table).Scan(c.dst); err != nil {
			return info, err
		}
	}
	if info.Users == 0 {
		return info, errors.New("Das Backup enthält keinen Benutzer – nach dem Einspielen wäre keine Anmeldung möglich.")
	}
	return info, nil
}

// Restore ersetzt den kompletten Datenbestand durch eine geprüfte Sicherung
// (SQLite-Backup-API, seitenweise und in einem Schritt; andere Verbindungen
// sehen danach den neuen Stand). Ältere Sicherungen werden anschließend migriert.
func (s *Store) Restore(ctx context.Context, path string) error {
	if _, err := CheckBackup(path); err != nil {
		return err
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	err = conn.Raw(func(dc any) error {
		rc, ok := dc.(interface {
			NewRestore(srcURI string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("SQLite-Treiber unterstützt keine Wiederherstellung")
		}
		b, err := rc.NewRestore("file:" + url.PathEscape(path) + "?mode=ro")
		if err != nil {
			return err
		}
		if _, err := b.Step(-1); err != nil { // alle Seiten in einem Schritt: atomar
			b.Finish()
			return err
		}
		return b.Finish()
	})
	conn.Close()
	if err != nil {
		return fmt.Errorf("Wiederherstellung: %w", err)
	}
	return s.migrate()
}

func (s *Store) tempPath(kind string) (string, error) {
	f, err := os.CreateTemp(s.Dir(), "."+kind+"-*.db")
	if err != nil {
		return "", err
	}
	name := f.Name()
	f.Close()
	return name, os.Remove(name) // VACUUM INTO verlangt eine noch nicht vorhandene Datei
}

// DataStats beschreibt den aktuellen Datenbestand (für die Backup-Seite).
func (s *Store) DataStats() (BackupInfo, error) {
	var info BackupInfo
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&info.SchemaVersion); err != nil {
		return info, err
	}
	var pages, free, size int64
	s.db.QueryRow("PRAGMA page_count").Scan(&pages)
	s.db.QueryRow("PRAGMA freelist_count").Scan(&free)
	s.db.QueryRow("PRAGMA page_size").Scan(&size)
	info.Bytes = (pages - free) * size
	err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM customers), (SELECT COUNT(*) FROM invoices),
		(SELECT COUNT(*) FROM receipts), (SELECT COUNT(*) FROM receipt_files), (SELECT COUNT(*) FROM bank_transactions)`).
		Scan(&info.Users, &info.Customers, &info.Invoices, &info.Receipts, &info.ReceiptFiles, &info.BankTx)
	return info, err
}
