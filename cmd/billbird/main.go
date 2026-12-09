// Billbird: Rechnungen, Kunden und Bankabgleich für die eigene Firma.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // Zeitzonen auch im minimalen Container

	"golang.org/x/term"

	"billbird/internal/auth"
	"billbird/internal/buildinfo"
	"billbird/internal/mail"
	"billbird/internal/psd2"
	"billbird/internal/store"
	"billbird/internal/stripe"
	"billbird/internal/web"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func usage() {
	fmt.Fprint(os.Stderr, `Billbird

Befehle:
  billbird serve                      Webserver starten (Standard)
  billbird user add <name> [--nur-lesen]
                                 Benutzer anlegen (Passwort wird abgefragt);
                                 --nur-lesen: Lesezugang, z. B. für die Steuerberatung
  billbird user rolle <name> voll|lesen
                                 Rolle ändern (voller Zugriff oder nur lesen)
  billbird user list                  Benutzer mit Rolle und Zwei-Faktor-Status
  billbird user passwd <name>         Passwort setzen
  billbird user reset-2fa <name>      Zwei-Faktor-Anmeldung entfernen
  billbird backup <datei.db.gz>       Backup mit allen Daten und Dokumenten schreiben
                                 (auch im laufenden Betrieb; ohne .gz ungepackt)
  billbird restore <datei.db.gz>      Backup einspielen (ersetzt ALLE Daten; der
                                 bisherige Stand wird vorher unter backups/ gesichert)
  billbird healthcheck                prüft, ob der Server antwortet (für Docker)
  billbird version                    Programmversion anzeigen

Umgebungsvariablen:
  ERP_ADDR             Adresse (Standard :8080)
  ERP_DATA_DIR         Datenverzeichnis (Standard ./data)
  ERP_INSECURE_COOKIES 1 = Cookies auch ohne HTTPS (nur lokal!)
  ERP_TRUST_PROXY      1 = Client-IP aus X-Forwarded-For (hinter Reverse Proxy)
  ERP_SESSION_HOURS    Dauer einer Anmeldung (Standard 12)
  ERP_ADMIN_USER / ERP_ADMIN_PASSWORD  legt beim ersten Start einen Benutzer an
`)
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "user":
		err = userCmd(args)
	case "backup":
		err = backupCmd(args)
	case "restore":
		err = restoreCmd(args)
	case "healthcheck":
		err = healthcheck()
	case "version", "--version":
		fmt.Println("Billbird", buildinfo.String())
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

func openStore() (*store.Store, error) {
	dir := env("ERP_DATA_DIR", "./data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return store.Open(filepath.Join(dir, "erp.db"))
}

func serve() error {
	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()
	// Für die Verfahrensdokumentation: seit wann welche Release-Version läuft.
	if err := st.RecordVersion(buildinfo.Version); err != nil {
		return fmt.Errorf("Programmversion speichern: %w", err)
	}

	if n, _ := st.CountUsers(); n == 0 {
		user, pw := os.Getenv("ERP_ADMIN_USER"), os.Getenv("ERP_ADMIN_PASSWORD")
		if user == "" || pw == "" {
			slog.Warn("noch kein Benutzer angelegt: docker compose exec billbird billbird user add <name>")
		} else {
			h, err := auth.HashPassword(pw)
			if err != nil {
				return err
			}
			if err := st.CreateUser(user, h); err != nil {
				return err
			}
			slog.Info("Benutzer angelegt – ERP_ADMIN_PASSWORD jetzt aus der Konfiguration entfernen", "user", user)
		}
	}

	hours := 12
	fmt.Sscan(env("ERP_SESSION_HOURS", "12"), &hours)
	cfg := web.Config{
		SecureCookies: os.Getenv("ERP_INSECURE_COOKIES") != "1",
		TrustProxy:    os.Getenv("ERP_TRUST_PROXY") == "1",
		SessionTTL:    time.Duration(hours) * time.Hour,
		Issuer:        env("ERP_ISSUER", "Billbird"),
		BaseURL:       strings.TrimRight(os.Getenv("ERP_BASE_URL"), "/"),
		BankSyncEvery: 8 * time.Hour,
	}
	if err := configureMail(&cfg.Mail); err != nil {
		return err
	}
	if cfg.Mail.Enabled() {
		slog.Info("e-mail-versand aktiv", "host", cfg.Mail.Host, "from", cfg.Mail.From)
	}
	if id, key := os.Getenv("ERP_EB_APP_ID"), os.Getenv("ERP_EB_KEY_FILE"); id != "" && key != "" {
		if cfg.Bank, err = psd2.New(id, key); err != nil {
			return fmt.Errorf("Enable Banking: %w", err)
		}
		if cfg.BaseURL == "" {
			slog.Warn("ERP_BASE_URL fehlt – die Bank kann nach der Freigabe nicht zurückleiten")
		}
		h := 0
		if fmt.Sscan(os.Getenv("ERP_BANK_SYNC_HOURS"), &h); h > 0 {
			cfg.BankSyncEvery = time.Duration(h) * time.Hour
		}
		slog.Info("automatischer kontoabruf aktiv", "alle", cfg.BankSyncEvery)
	}
	cfg.StripeSyncEvery = 6 * time.Hour
	if k, f := os.Getenv("ERP_STRIPE_KEY"), os.Getenv("ERP_STRIPE_KEY_FILE"); k != "" || f != "" {
		if f != "" {
			cfg.Stripe, err = stripe.NewFromFile(f)
		} else {
			cfg.Stripe, err = stripe.New(k)
		}
		if err != nil {
			return fmt.Errorf("Stripe: %w", err)
		}
		h := 0
		if fmt.Sscan(os.Getenv("ERP_STRIPE_SYNC_HOURS"), &h); h > 0 {
			cfg.StripeSyncEvery = time.Duration(h) * time.Hour
		}
		if !cfg.Stripe.Restricted() {
			slog.Warn("Stripe: voller Geheimschlüssel – empfohlen ist ein eingeschränkter Schlüssel (rk_…) nur mit Leserechten")
		}
		if v, f := os.Getenv("ERP_STRIPE_WEBHOOK_SECRET"), os.Getenv("ERP_STRIPE_WEBHOOK_SECRET_FILE"); v != "" || f != "" {
			if cfg.StripeWebhook, err = stripe.LoadWebhookSecret(v, f); err != nil {
				return fmt.Errorf("Stripe-Webhook: %w", err)
			}
			slog.Info("stripe-benachrichtigungen aktiv", "pfad", "/stripe/webhook")
		}
		slog.Info("stripe-anbindung aktiv", "live", cfg.Stripe.Live(), "alle", cfg.StripeSyncEvery)
	}
	srv, err := web.New(cfg, st)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Addr:              env("ERP_ADDR", ":8080"),
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv.StartJobs(ctx) // wiederkehrende Rechnungen, Kontoabruf, Aufräumen
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	slog.Info("Billbird läuft", "version", buildinfo.String(), "addr", hs.Addr)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func readPassword() (string, error) {
	if pw := os.Getenv("ERP_PASSWORD"); pw != "" {
		return pw, nil
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "Passwort: ")
		a, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(os.Stderr, "Wiederholen: ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			return "", errors.New("Passwörter stimmen nicht überein")
		}
		return string(a), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func userCmd(args []string) error {
	role := store.RoleAdmin
	if len(args) == 3 && args[0] == "add" && args[2] == "--nur-lesen" {
		role, args = store.RoleReader, args[:2]
	}
	valid := len(args) == 2 || (len(args) == 1 && args[0] == "list") || (len(args) == 3 && args[0] == "rolle")
	if !valid {
		usage()
		return errors.New("Aufruf: billbird user add|passwd|reset-2fa <name>, user rolle <name> voll|lesen oder user list")
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()
	if args[0] == "list" {
		users, err := st.Users()
		if err != nil {
			return err
		}
		for _, u := range users {
			r, tf := "voll", "ohne 2FA"
			if u.ReadOnly() {
				r = "lesen"
			}
			if u.HasTOTP() {
				tf = "mit 2FA"
			}
			fmt.Printf("%-24s %-6s %s\n", u.Username, r, tf)
		}
		return nil
	}
	sub, name := args[0], args[1]
	switch sub {
	case "rolle":
		newRole := map[string]string{"voll": store.RoleAdmin, "lesen": store.RoleReader}[args[2]]
		if newRole == "" {
			return errors.New("Rolle muss voll oder lesen sein")
		}
		u, err := st.UserByName(name)
		if err != nil {
			return err
		}
		if err := st.SetRole(u.ID, newRole); err != nil {
			return err
		}
		st.Audit("cli", "rolle geändert", "", 0, name+": "+args[2])
		fmt.Println("Rolle gesetzt:", name, args[2])
		return nil
	case "add", "passwd":
		pw, err := readPassword()
		if err != nil {
			return err
		}
		h, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		if sub == "add" {
			if err := st.CreateUserRole(name, h, role); err != nil {
				return err
			}
			st.Audit("cli", "benutzer angelegt", "", 0, name+" ("+role+")")
			if role == store.RoleReader {
				fmt.Println("Benutzer mit Lesezugang angelegt:", name)
			} else {
				fmt.Println("Benutzer angelegt:", name)
			}
			return nil
		}
		u, err := st.UserByName(name)
		if err != nil {
			return err
		}
		if err := st.SetPassword(u.ID, h); err != nil {
			return err
		}
		st.DeleteUserSessions(u.ID, "")
		st.Audit("cli", "passwort gesetzt", "", 0, name)
		fmt.Println("Passwort gesetzt, alle Sitzungen abgemeldet.")
	case "reset-2fa":
		u, err := st.UserByName(name)
		if err != nil {
			return err
		}
		if err := st.SetTOTP(u.ID, ""); err != nil {
			return err
		}
		st.Audit("cli", "2FA zurückgesetzt", "", 0, name)
		fmt.Println("Zwei-Faktor-Anmeldung entfernt.")
	default:
		return errors.New("unbekannter Unterbefehl: " + sub)
	}
	return nil
}

func backupCmd(args []string) error {
	if len(args) != 1 {
		return errors.New("Aufruf: billbird backup <datei>")
	}
	if _, err := os.Stat(args[0]); err == nil {
		return errors.New("Zieldatei existiert bereits")
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Backup(args[0]); err != nil {
		return err
	}
	fmt.Println("Backup geschrieben:", args[0])
	return nil
}

func restoreCmd(args []string) error {
	if len(args) != 1 {
		return errors.New("Aufruf: billbird restore <datei.db.gz>")
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()
	tmp, info, err := st.ReceiveBackup(f, 1<<40)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	dir := filepath.Join(st.Dir(), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	safety := filepath.Join(dir, "vor-wiederherstellung-"+time.Now().Format("2006-01-02-150405")+".db.gz")
	if err := st.Backup(safety); err != nil {
		return fmt.Errorf("Sicherung des aktuellen Stands fehlgeschlagen, nichts verändert: %w", err)
	}
	if err := st.Restore(context.Background(), tmp); err != nil {
		return fmt.Errorf("Einspielen fehlgeschlagen, bisheriger Stand unverändert: %w", err)
	}
	st.Audit("cli", "backup eingespielt", "", 0, filepath.Base(args[0]))
	fmt.Printf("Backup eingespielt: %d Rechnungen, %d Belege (%d Dateien), %d Kunden, %d Bankumsätze.\nVorheriger Stand: %s\n",
		info.Invoices, info.Receipts, info.ReceiptFiles, info.Customers, info.BankTx, safety)
	return nil
}

func healthcheck() error {
	addr := env("ERP_ADDR", ":8080")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Status %d", resp.StatusCode)
	}
	return nil
}

// configureMail liest die SMTP-Zugangsdaten aus der Umgebung. Das Passwort kann
// auch aus einer Datei kommen (ERP_SMTP_PASSWORD_FILE, z. B. Docker-Secret).
func configureMail(c *mail.Config) error {
	c.Host, c.User, c.From, c.FromName = os.Getenv("ERP_SMTP_HOST"), os.Getenv("ERP_SMTP_USER"), os.Getenv("ERP_SMTP_FROM"), os.Getenv("ERP_SMTP_FROM_NAME")
	c.Mode = strings.ToLower(env("ERP_SMTP_MODE", "starttls"))
	c.Password = os.Getenv("ERP_SMTP_PASSWORD")
	if f := os.Getenv("ERP_SMTP_PASSWORD_FILE"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("ERP_SMTP_PASSWORD_FILE: %w", err)
		}
		c.Password = strings.TrimSpace(string(b))
	}
	c.Port = 587
	if c.Mode == "tls" {
		c.Port = 465
	}
	if p := os.Getenv("ERP_SMTP_PORT"); p != "" {
		if _, err := fmt.Sscan(p, &c.Port); err != nil {
			return fmt.Errorf("ERP_SMTP_PORT: %w", err)
		}
	}
	if c.Host != "" && c.From == "" {
		return errors.New("ERP_SMTP_FROM fehlt")
	}
	switch c.Mode {
	case "starttls", "tls", "none":
	default:
		return errors.New("ERP_SMTP_MODE muss starttls, tls oder none sein")
	}
	return nil
}
