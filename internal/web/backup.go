package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"billbird/internal/auth"
	"billbird/internal/store"
)

const (
	maxBackupUpload   = 8 << 30  // gepackt
	maxBackupUnpacked = 32 << 30 // entpackt
	backupTimeout     = time.Hour
)

var backupNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.db(\.gz)?$`)

type backupFile struct {
	Name    string
	Size    int64
	ModTime time.Time
}

func (s *Server) backupDir() string { return filepath.Join(s.st.Dir(), "backups") }

// backupFiles listet die Sicherungen im Datenverzeichnis (z. B. die automatische
// Sicherung vor jeder Wiederherstellung), neueste zuerst.
func (s *Server) backupFiles() []backupFile {
	entries, _ := os.ReadDir(s.backupDir())
	var out []backupFile
	for _, e := range entries {
		if e.IsDir() || !backupNameRe.MatchString(e.Name()) {
			continue
		}
		if fi, err := e.Info(); err == nil {
			out = append(out, backupFile{e.Name(), fi.Size(), fi.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	return out
}

func (s *Server) renderBackup(w http.ResponseWriter, rs *reqState, errMsg string) error {
	stats, err := s.st.DataStats()
	if err != nil {
		return err
	}
	return s.render(w, rs, "backup", Page{Title: "Datensicherung", Nav: "backup", Error: errMsg, Data: map[string]any{
		"Stats": stats, "Files": s.backupFiles(), "MaxUpload": humanBytes(maxBackupUpload),
	}})
}

func (s *Server) backupPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	return s.renderBackup(w, rs, "")
}

func backupFileName(t time.Time) string {
	return "billbird-backup-" + t.In(store.Loc).Format("2006-01-02-1504") + ".db.gz"
}

// backupDownload streamt eine frische, gepackte Sicherung an den Browser.
func (s *Server) backupDownload(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	rc := http.NewResponseController(w)
	rc.SetWriteDeadline(time.Now().Add(backupTimeout))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+backupFileName(time.Now())+`"`)
	if err := s.st.WriteBackup(w); err != nil {
		// Kopfzeilen sind evtl. schon gesendet: abbrechen, damit keine halbe Datei als gültig erscheint
		slog.Error("backup", "err", err)
		panic(http.ErrAbortHandler)
	}
	s.st.Audit(rs.user.Username, "backup heruntergeladen", "", 0, "")
	return nil
}

func (s *Server) backupFile(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	name := r.PathValue("name")
	if !backupNameRe.MatchString(name) {
		return notFound()
	}
	f, err := os.Open(filepath.Join(s.backupDir(), name))
	if err != nil {
		return notFound()
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return notFound()
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(backupTimeout))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, fi.ModTime(), f)
	return nil
}

// readField liest ein kleines Formularfeld aus einem Multipart-Stream.
func readField(p *multipart.Part) string {
	b, _ := io.ReadAll(io.LimitReader(p, 4<<10))
	return string(b)
}

// backupRestore liest den Upload als Stream (ohne ihn ganz in den Speicher oder
// nach /tmp zu laden). Reihenfolge im Formular: csrf, password, confirm, file.
func (s *Server) backupRestore(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(backupTimeout))
	rc.SetWriteDeadline(time.Now().Add(backupTimeout))
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupUpload)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("Formular nicht lesbar")
	}
	var csrfOK, pwOK, confirmed bool
	var tmp string
	var info store.BackupInfo
	defer func() {
		if tmp != "" {
			os.Remove(tmp)
		}
	}()
	for tmp == "" {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return s.renderBackup(w, rs, "Die Datei ist zu groß (höchstens "+humanBytes(maxBackupUpload)+").")
			}
			return badRequest("Formular nicht lesbar")
		}
		switch p.FormName() {
		case "csrf":
			csrfOK = secureEqual(readField(p), rs.sess.CSRF)
			if !csrfOK {
				http.Error(w, "Sicherheitstoken ungültig – bitte Seite neu laden", http.StatusForbidden)
				return nil
			}
		case "password":
			pwOK = auth.VerifyPassword(readField(p), rs.user.PasswordHash)
		case "confirm":
			confirmed = readField(p) == "1"
		case "file":
			switch {
			case !csrfOK:
				http.Error(w, "Sicherheitstoken ungültig – bitte Seite neu laden", http.StatusForbidden)
				return nil
			case !pwOK:
				return s.renderBackup(w, rs, "Das Passwort ist falsch.")
			case !confirmed:
				return s.renderBackup(w, rs, "Bitte bestätigen, dass alle aktuellen Daten ersetzt werden.")
			}
			if p.FileName() == "" {
				return s.renderBackup(w, rs, "Bitte eine Backup-Datei auswählen.")
			}
			path, i, err := s.st.ReceiveBackup(p, maxBackupUnpacked)
			if err != nil {
				var mbe *http.MaxBytesError
				if errors.As(err, &mbe) {
					return s.renderBackup(w, rs, "Die Datei ist zu groß (höchstens "+humanBytes(maxBackupUpload)+").")
				}
				return s.renderBackup(w, rs, err.Error())
			}
			tmp, info = path, i
		}
	}
	if tmp == "" {
		if !csrfOK {
			http.Error(w, "Sicherheitstoken ungültig – bitte Seite neu laden", http.StatusForbidden)
			return nil
		}
		return s.renderBackup(w, rs, "Bitte eine Backup-Datei auswählen.")
	}

	// Ab hier keine Hintergrundjobs und keine Bankverarbeitung parallel.
	s.procMu.Lock()
	defer s.procMu.Unlock()

	// Sicherheitskopie des aktuellen Stands, damit sich das Einspielen rückgängig machen lässt.
	if err := os.MkdirAll(s.backupDir(), 0o700); err != nil {
		return err
	}
	safety := filepath.Join(s.backupDir(), "vor-wiederherstellung-"+time.Now().In(store.Loc).Format("2006-01-02-150405")+".db.gz")
	if err := s.st.Backup(safety); err != nil {
		return s.renderBackup(w, rs, "Sicherung des aktuellen Stands fehlgeschlagen, es wurde nichts verändert: "+err.Error())
	}
	user := rs.user.Username
	if err := s.st.Restore(r.Context(), tmp); err != nil {
		slog.Error("restore", "err", err)
		return s.renderBackup(w, rs, "Einspielen fehlgeschlagen, der bisherige Stand ist unverändert: "+err.Error())
	}
	s.st.Audit(user, "backup eingespielt", "", 0, fmt.Sprintf("%d Rechnungen, %d Belege; vorheriger Stand in %s", info.Invoices, info.Receipts, filepath.Base(safety)))
	slog.Info("backup eingespielt", "user", user, "safety", safety)
	go s.indexFiles(context.Background()) // Dateitext älterer Sicherungen für die Volltextsuche nachholen

	// Sitzungen stammen jetzt aus dem Backup: neu anmelden.
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.cfg.SecureCookies, SameSite: http.SameSiteStrictMode})
	return s.render(w, nil, "backup_restored", Page{Title: "Backup eingespielt", Data: map[string]any{
		"Info": info, "Safety": filepath.Base(safety),
	}})
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return strings.Replace(fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp]), ".", ",", 1)
}
