// Package web: HTTP-Oberfläche (serverseitig gerenderte Seiten) und JSON-API.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"billbird/internal/buildinfo"
	"billbird/internal/invoice"
	"billbird/internal/mail"
	"billbird/internal/money"
	"billbird/internal/psd2"
	"billbird/internal/store"
	"billbird/internal/stripe"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type Config struct {
	SecureCookies bool          // nur über HTTPS (Standard; hinter Reverse Proxy)
	TrustProxy    bool          // X-Forwarded-For für die Client-IP verwenden
	SessionTTL    time.Duration // Lebensdauer einer Anmeldung
	Issuer        string        // Name in der Authenticator-App

	BaseURL       string        // öffentliche Adresse, z. B. https://billbird.example.de (für die Bank-Weiterleitung)
	Mail          mail.Config   // SMTP für den Rechnungsversand
	Bank          *psd2.Client  // automatischer Kontoabruf (nil = nicht eingerichtet)
	BankSyncEvery time.Duration // Abstand der automatischen Abrufe

	Stripe          *stripe.Client // Stripe-Anbindung (nil = nicht eingerichtet)
	StripeSyncEvery time.Duration
	StripeWebhook   string // Signaturgeheimnis whsec_… ("" = keine Benachrichtigungen)
}

type Server struct {
	cfg     Config
	st      *store.Store
	tpls    map[string]*template.Template
	limiter *limiter
	// portalLimiter: Sperre nach ungültigen Portal-Links, getrennt von der Anmeldung
	portalLimiter *limiter
	handler       http.Handler

	procMu sync.Mutex // Abgleich, Abruf und wiederkehrende Rechnungen nie parallel

	stripeKick                   chan struct{} // Webhook: Abruf anstoßen
	stripeKickDelay, stripeRetry time.Duration

	aspspMu    sync.Mutex
	aspspCache []psd2.ASPSP
	aspspTime  time.Time
}

func New(cfg Config, st *store.Store) (*Server, error) {
	s := &Server{cfg: cfg, st: st, limiter: newLimiter(), portalLimiter: newLimiter(),
		stripeKick: make(chan struct{}, 1), stripeKickDelay: 5 * time.Second, stripeRetry: time.Minute}
	st.SetTimesheetRenderer(invoice.RenderTimesheet) // Stundennachweis beim Festschreiben
	if err := s.parseTemplates(); err != nil {
		return nil, err
	}
	s.handler = s.routes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

func (s *Server) cookieName() string {
	if s.cfg.SecureCookies {
		return "__Host-erp"
	}
	return "erp"
}

func (s *Server) routes() http.Handler {
	m := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	m.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.st.Ping(); err != nil {
			http.Error(w, "db", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})

	m.HandleFunc("GET /login", s.loginPage)
	m.HandleFunc("POST /login", s.loginSubmit)
	m.HandleFunc("GET /login/2fa", s.mfaPage)
	m.HandleFunc("POST /login/2fa", s.mfaSubmit)

	page := func(pattern string, h appHandler) { m.Handle(pattern, s.app(h)) }
	page("POST /logout", s.logout)
	page("GET /{$}", s.dashboard)
	page("GET /search", s.searchPage)

	page("GET /customers", s.customerList)
	page("GET /customers/export.csv", s.customerExport)
	page("POST /customers/import", s.customerImport)
	page("GET /customers/new", s.customerForm)
	page("POST /customers", s.customerSave)
	page("GET /customers/{id}", s.customerForm)
	page("POST /customers/{id}", s.customerSave)

	page("GET /invoices", s.invoiceList)
	page("GET /invoices/export.csv", s.invoiceExport)
	page("GET /invoices/new", s.invoiceNew)
	page("POST /invoices", s.invoiceSave)
	page("GET /invoices/{id}", s.invoiceShow)
	page("POST /invoices/{id}", s.invoiceSave)
	page("POST /invoices/{id}/delete", s.invoiceDelete)
	page("POST /invoices/{id}/finalize", s.invoiceFinalize)
	page("POST /invoices/{id}/paid", s.invoicePaid)
	page("POST /payments/{id}/delete", s.paymentDelete)
	page("POST /invoices/{id}/skonto", s.invoiceSkonto)
	page("POST /invoices/{id}/skonto/delete", s.invoiceSkontoDelete)
	page("POST /invoices/{id}/writeoff", s.invoiceWriteOff)
	page("POST /invoices/{id}/writeoff/delete", s.invoiceWriteOffDelete)
	page("GET /outbox", s.outboxPage)
	page("POST /invoices/{id}/cancel", s.invoiceCancel)
	page("POST /invoices/{id}/copy", s.invoiceCopy)
	page("GET /invoices/{id}/pdf", s.invoicePDF)
	page("GET /invoices/{id}/xml", s.invoiceXML)
	page("GET /invoices/{id}/stundennachweis", s.invoiceTimesheet)
	page("POST /invoices/{id}/send", s.invoiceSend)
	page("POST /invoices/{id}/pending/dismiss", s.invoicePendingDismiss)
	page("POST /invoices/{id}/category", s.invoiceCategory)
	page("POST /invoices/{id}/eur-year", s.invoiceEURYear)
	page("GET /dunning", s.dunningPage)
	page("GET /projects", s.projectList)
	page("GET /projects/new", s.projectNew)
	page("POST /projects", s.projectSave)
	page("GET /projects/{id}", s.projectShow)
	page("GET /projects/{id}/edit", s.projectEdit)
	page("POST /projects/{id}", s.projectSave)
	page("POST /projects/{id}/delete", s.projectDelete)
	page("POST /projects/{id}/tasks", s.taskAdd)
	page("POST /tasks/{id}", s.taskUpdate)
	page("GET /projects/{id}/bill", s.projectBillForm)
	page("POST /projects/{id}/bill", s.projectBill)
	page("POST /projects/link", s.projectLink)
	page("GET /times", s.timesPage)
	page("GET /times/export.csv", s.timesExport)
	page("GET /times/report", s.timesReport)
	page("POST /times", s.timeSave)
	page("GET /times/{id}", s.timeEdit)
	page("POST /times/{id}", s.timeSave)
	page("POST /times/{id}/delete", s.timeDelete)
	page("POST /timer/start", s.timerStart)
	page("POST /timer/stop", s.timerStop)
	page("GET /articles", s.articleList)
	page("GET /articles/new", s.articleForm)
	page("GET /articles/export.csv", s.articleExport)
	page("POST /articles/import", s.articleImport)
	page("POST /articles", s.articleSave)
	page("GET /articles/{id}", s.articleForm)
	page("POST /articles/{id}", s.articleSave)
	page("POST /articles/{id}/delete", s.articleDelete)
	page("GET /quotes", s.quoteList)
	page("GET /quotes/export.csv", s.quoteExport)
	page("GET /quotes/new", s.quoteNew)
	page("POST /quotes", s.quoteSave)
	page("GET /quotes/{id}", s.quoteShow)
	page("POST /quotes/{id}", s.quoteSave)
	page("POST /quotes/{id}/delete", s.quoteDelete)
	page("POST /quotes/{id}/issue", s.quoteIssue)
	page("POST /quotes/{id}/status", s.quoteStatus)
	page("POST /quotes/{id}/invoice", s.quoteInvoice)
	page("POST /quotes/{id}/deposit", s.quoteDeposit)
	page("GET /quotes/{id}/pdf", s.quotePDF)
	page("POST /quotes/{id}/send", s.quoteSend)
	page("POST /quotes/{id}/copy", s.quoteCopy)
	page("POST /invoices/{id}/dunnings", s.dunningCreate)
	page("GET /dunnings/{id}/pdf", s.dunningPDF)
	page("POST /dunnings/{id}/send", s.dunningSend)

	page("GET /recurring", s.recurringList)
	page("GET /recurring/new", s.recurringForm)
	page("POST /recurring", s.recurringSave)
	page("POST /recurring/run", s.recurringRun)
	page("GET /recurring/{id}", s.recurringForm)
	page("POST /recurring/{id}", s.recurringSave)
	page("POST /recurring/{id}/delete", s.recurringDelete)

	page("GET /suppliers", s.supplierList)
	page("GET /suppliers/export.csv", s.supplierExport)
	page("POST /suppliers/import", s.supplierImport)
	page("GET /suppliers/new", s.supplierForm)
	page("POST /suppliers", s.supplierSave)
	page("GET /suppliers/{id}", s.supplierForm)
	page("POST /suppliers/{id}", s.supplierSave)
	page("POST /suppliers/{id}/delete", s.supplierDelete)
	page("POST /suppliers/{id}/merge", s.supplierMerge)
	page("POST /suppliers/{id}/alias/delete", s.supplierAliasDelete)
	page("GET /receipts", s.receiptList)
	page("GET /receipts/export.csv", s.receiptExport)
	page("GET /receipts/new", s.receiptNew)
	page("POST /receipts", s.receiptSave)
	page("POST /receipts/upload", s.receiptUpload)
	page("GET /receipts/{id}", s.receiptShow)
	page("GET /receipts/girocode/{id}", s.receiptGiroCode)
	page("POST /receipts/{id}", s.receiptSave)
	page("POST /receipts/{id}/delete", s.receiptDelete)
	page("POST /receipts/{id}/rebill", s.receiptRebill)
	page("POST /customers/{id}/persons", s.personSave)
	page("POST /suppliers/{id}/persons", s.personSave)
	page("POST /persons/{id}/delete", s.personDelete)
	page("POST /receipts/{id}/files", s.receiptFileAdd)
	page("GET /receipts/files/{id}", s.receiptFileGet)
	page("POST /receipts/files/{id}/delete", s.receiptFileDelete)

	page("GET /backup", s.backupPage)
	page("GET /portal", s.portalPage)
	page("POST /portal/links", s.portalCreate)
	page("POST /portal/links/{id}/revoke", s.portalRevoke)
	page("POST /portal/revoke-all", s.portalRevokeAll)
	// Kundenportal ohne Sitzung: Zugriff nur mit geheimem Link (siehe portal.go)
	m.HandleFunc("GET /p/{token}", s.portalPublic(s.portalView))
	m.HandleFunc("GET /p/{token}/{art}/{id}/{file}", s.portalPublic(s.portalFile))
	page("GET /gobd", s.gobdPage)
	page("GET /gobd/export", s.gobdDownload)
	page("POST /backup/download", s.backupDownload)
	page("GET /backup/files/{name}", s.backupFile)
	m.Handle("POST /backup/restore", s.appWith(s.backupRestore, true))

	page("GET /reports", s.reportsPage)
	page("GET /reports/kategorie", s.categoryReport)
	page("GET /reports/euer", s.euerPage)
	page("GET /reports/steuer", s.taxPage)
	page("POST /reports/steuer", s.taxSave)
	page("GET /reports/euer.csv", s.euerCSV)
	page("GET /reports/anlagen", s.assetPage)
	page("GET /reports/anlagen.csv", s.assetCSV)

	page("GET /bank/connect", s.bankConnectPage)
	page("POST /bank/connect", s.bankConnectStart)
	m.HandleFunc("GET /bank/connect/callback", s.bankConnectCallback) // ohne Sitzung: SameSite=Strict
	page("POST /bank/sync", s.bankSyncNow)
	page("POST /bank/connections/{id}/delete", s.bankConnectionDelete)
	page("POST /bank/{id}/assign-receipt", s.bankAssignReceipt)
	page("POST /bank/{id}/stripe-payout", s.bankAssignStripePayout)

	m.HandleFunc("POST /stripe/webhook", s.stripeWebhook) // ohne Sitzung: von Stripe signiert
	page("GET /stripe", s.stripePage)
	page("POST /stripe/sync", s.stripeSyncNow)
	page("POST /stripe/settings", s.stripeSettingsSave)
	page("POST /stripe/tx/{sid}/done", s.stripeTxDone)
	page("GET /bank", s.bankList)
	page("GET /bank/export.csv", s.bankExport)
	page("POST /bank/import", s.bankImport)
	page("POST /bank/process", s.bankProcess)
	page("POST /bank/{id}/assign", s.bankAssign)
	page("POST /bank/{id}/status", s.bankStatus)
	page("POST /bank/{id}/accept", s.bankAccept)

	page("GET /rules", s.ruleList)
	page("GET /rules/new", s.ruleForm)
	page("POST /rules", s.ruleSave)
	page("GET /rules/{id}", s.ruleForm)
	page("POST /rules/{id}", s.ruleSave)
	page("POST /rules/{id}/delete", s.ruleDelete)
	page("GET /expense-rules/new", s.expenseRuleForm)
	page("POST /expense-rules", s.expenseRuleSave)
	page("GET /expense-rules/{id}", s.expenseRuleForm)
	page("POST /expense-rules/{id}", s.expenseRuleSave)
	page("POST /expense-rules/{id}/delete", s.expenseRuleDelete)

	page("GET /settings", s.settingsPage)
	page("POST /settings", s.settingsSave)
	page("POST /settings/testmail", s.settingsTestMail)
	page("POST /settings/small-business/delete", s.smallBusinessDelete)
	page("GET /settings/logo.png", s.logoImage)
	page("POST /settings/logo", s.logoUpload)
	page("POST /settings/logo/delete", s.logoDelete)
	page("GET /settings/design/{name}", s.designImage)
	page("POST /settings/design/{name}", s.designUpload)
	page("POST /settings/design/{name}/delete", s.designDelete)
	page("GET /settings/vorlagen", s.docTemplateList)
	page("POST /settings/vorlagen", s.docTemplateSave)
	page("POST /settings/vorlagen/{id}/delete", s.docTemplateDelete)
	page("GET /settings/felder", s.customFieldList)
	page("POST /settings/felder", s.customFieldSave)
	page("POST /settings/felder/{id}/delete", s.customFieldDelete)
	page("GET /settings/categories", s.categoryList)
	page("POST /settings/categories", s.categorySave)
	page("POST /settings/categories/{key}/delete", s.categoryDelete)
	page("GET /settings/verfahrensdoku", s.procdocPage)
	page("POST /settings/verfahrensdoku", s.procdocSave)
	page("GET /settings/verfahrensdoku/{id}/pdf", s.procdocPDF)
	page("GET /account", s.accountPage)
	page("POST /account/password", s.accountPassword)
	page("POST /account/totp/setup", s.totpSetup)
	page("POST /account/totp/enable", s.totpEnable)
	page("POST /account/totp/disable", s.totpDisable)
	page("POST /account/tokens", s.tokenCreate)
	page("POST /account/tokens/{id}/delete", s.tokenDelete)
	page("GET /audit", s.auditPage)

	s.apiRoutes(m)
	return s.secure(m)
}

// assetVersion hängt an CSS/JS-Links, damit Browser nach einem Update neu laden.
var assetVersion = func() string {
	h := sha256.New()
	fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := staticFS.ReadFile(p)
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:10]
}()

func init() {
	// distroless hat keine mime.types – Schriften sonst als application/octet-stream
	mime.AddExtensionType(".woff2", "font/woff2")
}

func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		h.ServeHTTP(w, r)
	})
}

// secure setzt Sicherheits-Header, prüft die Herkunft von Formularen, fängt
// Panics ab und protokolliert Anfragen.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if s.cfg.SecureCookies {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(r.URL.Path, "/api/") {
			if !sameOrigin(r) {
				http.Error(w, "Anfrage von fremder Herkunft abgelehnt", http.StatusForbidden)
				return
			}
		}
		rw := &statusWriter{ResponseWriter: w, status: 200}
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler { // gewollter Abbruch, z. B. Backup-Download mit Fehler
					panic(rec)
				}
				slog.Error("panic", "err", rec, "path", r.URL.Path)
				http.Error(rw, "Interner Fehler", http.StatusInternalServerError)
			}
			if r.URL.Path != "/healthz" && !strings.HasPrefix(r.URL.Path, "/static/") {
				slog.Info("http", "method", r.Method, "path", logPath(r.URL.Path), "status", rw.status, "ms", time.Since(start).Milliseconds(), "ip", s.clientIP(r))
			}
		}()
		next.ServeHTTP(rw, r)
	})
}

// sameOrigin: Browser senden bei POST Origin bzw. Sec-Fetch-Site mit.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}
	origin := r.Header.Get("Origin")
	if origin == "" || origin == "null" {
		return origin == ""
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

// Unwrap erlaubt http.ResponseController (längere Zeitlimits für Backups).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// ---------- Anwendungs-Handler mit Sitzung ----------

type ctxKey struct{}

type reqState struct {
	user *store.User
	sess *store.Session
	// project: Projektauswahl aus der Anfrage (?projekt= beim Anlegen, Feld „project“ beim Speichern);
	// projectSet = vorhanden, sonst gilt die gespeicherte Zuordnung
	project    int64
	projectSet bool
}

type appHandler func(w http.ResponseWriter, r *http.Request, rs *reqState) error

// httpError ist ein Fehler mit HTTP-Status, den der Nutzer sehen darf.
type httpError struct {
	status int
	msg    string
}

func (e httpError) Error() string { return e.msg }

func notFound() error           { return httpError{404, "Nicht gefunden"} }
func badRequest(m string) error { return httpError{400, m} }

func (s *Server) app(h appHandler) http.Handler { return s.appWith(h, false) }

// appWith mit stream=true liest POST-Daten nicht vorab ein (große Uploads wie
// Backups); der Handler prüft das CSRF-Token dann selbst (siehe backupRestore).
func (s *Server) appWith(h appHandler, stream bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs, ok := s.session(r)
		if !ok || !rs.sess.MFAOK {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/login", http.StatusSeeOther)
			} else {
				http.Error(w, "Nicht angemeldet", http.StatusUnauthorized)
			}
			return
		}
		if rs.user.ReadOnly() && !readerAllowed(r) {
			http.Error(w, "Nur Lesezugriff: Dieses Benutzerkonto darf nichts ändern.", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && !stream {
			r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
			if err := r.ParseMultipartForm(20 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
				http.Error(w, "Formular nicht lesbar", http.StatusBadRequest)
				return
			}
			if !secureEqual(r.PostFormValue("csrf"), rs.sess.CSRF) {
				http.Error(w, "Sicherheitstoken ungültig – bitte Seite neu laden", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		if err := h(w, r, rs); err != nil {
			var he httpError
			if errors.As(err, &he) {
				http.Error(w, he.msg, he.status)
				return
			}
			var ve store.ValidationError
			if errors.As(err, &ve) {
				http.Error(w, ve.Msg, http.StatusBadRequest)
				return
			}
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "Nicht gefunden", http.StatusNotFound)
				return
			}
			slog.Error("handler", "path", r.URL.Path, "err", err)
			http.Error(w, "Interner Fehler", http.StatusInternalServerError)
		}
	})
}

func (s *Server) session(r *http.Request) (*reqState, bool) {
	c, err := r.Cookie(s.cookieName())
	if err != nil || c.Value == "" {
		return nil, false
	}
	sess, err := s.st.Session(hashToken(c.Value))
	if err != nil {
		return nil, false
	}
	u, err := s.st.UserByID(sess.UserID)
	if err != nil {
		return nil, false
	}
	return &reqState{user: u, sess: sess}, true
}

func (s *Server) flash(rs *reqState, msg string) { s.st.SetFlash(rs.sess.TokenHash, msg) }

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, rs *reqState, to, msg string) error {
	if msg != "" {
		s.flash(rs, msg)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}

// ---------- Templates ----------

type Page struct {
	Title string
	Nav   string
	User  *store.User
	CSRF  string
	Flash string
	Error string
	Data  any
	// Urgent: Anzahl dringender Hinweise (Markierung im Menü); haveUrgent: schon berechnet
	Urgent     int
	haveUrgent bool
}

func (s *Server) parseTemplates() error {
	funcs := template.FuncMap{
		"eur": money.EUR,
		// dict baut eine Map aus Schlüssel-Wert-Paaren (Parameter für Template-Bausteine)
		"dict": func(kv ...any) (map[string]any, error) {
			if len(kv)%2 != 0 {
				return nil, errors.New("dict: ungerade Anzahl")
			}
			m := make(map[string]any, len(kv)/2)
			for i := 0; i < len(kv); i += 2 {
				k, ok := kv[i].(string)
				if !ok {
					return nil, errors.New("dict: Schlüssel muss Text sein")
				}
				m[k] = kv[i+1]
			}
			return m, nil
		},
		"list":    func(v ...string) []string { return v },
		"qty":     func(v int64) string { return money.FormatTrim(v, 3) },
		"rate":    money.Rate,
		"inCents": func(v int64) string { return money.Input(v, 2) },
		"inQty":   func(v int64) string { return money.Input(v, 3) },
		"inRate":  func(v int64) string { return money.Input(v, 2) },
		"date": func(d string) string {
			if len(d) >= 10 {
				if t, err := time.Parse("2006-01-02", d[:10]); err == nil {
					return t.Format("02.01.2006")
				}
			}
			return d
		},
		"datetime": func(ts string) string {
			t, err := time.Parse(time.RFC3339, ts)
			if err != nil {
				return ts
			}
			return t.In(store.Loc).Format("02.01.2006 15:04")
		},
		"statusLabel":  statusLabel,
		"docTypeLabel": store.DocTypeLabel,
		"hasID":        func(ids []int64, id int64) bool { return slices.Contains(ids, id) },
		// Abschlags-/Schlussrechnungen: Schlussrechnung, die einen Abschlag abzieht; Abschläge eines Angebots
		"finalOf": func(id int64) struct {
			ID     int64
			Number string
		} {
			fid, num := s.st.FinalOf(id)
			return struct {
				ID     int64
				Number string
			}{fid, num}
		},
		"quoteDeposits": func(id int64) []store.Invoice { l, _ := s.st.QuoteDeposits(id); return l },
		"docKind":       docKindLabel,
		"paymentSource": store.PaymentSourceLabel,
		"dunningLevel":  store.DunningLevelName,
		"quoteStatus":   store.QuoteStatusLabel,
		"iban":          formatIBAN,
		"taxExemptions": func() []store.TaxExemption { return store.TaxExemptions },
		"neg":           func(v int64) bool { return v < 0 },
		"negate":        func(v int64) int64 { return -v },
		"abs": func(v int64) int64 {
			if v < 0 {
				return -v
			}
			return v
		},
		"dict2": func(a, b any) map[string]any { return map[string]any{"A": a, "B": b} },
		// dict2x: Schlüssel-Wert-Paare als Map ("K1", v1, "K2", v2, …)
		"dict2x": func(kv ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				if k, ok := kv[i].(string); ok {
					m[k] = kv[i+1]
				}
			}
			return m
		},
		// portalLinks: aktive Portal-Links zu einem Kunden oder Dokument (für die Karte „Link für den Kunden“)
		"portalLinks": func(kind string, id int64) []store.PortalLink {
			list, _ := s.st.PortalLinks(store.PortalLinkFilter{Kind: kind, TargetID: id, ActiveOnly: true})
			return list
		},
		// Projekte und Zeiten
		"minutes":      store.FormatMinutes,
		"hoursMilli":   func(m int64) string { return money.FormatTrim(store.HoursMilli(m), 3) },
		"projectState": func(st string) string { return store.ProjectStatuses[st] },
		// projectOptions: Projekte für eine Auswahl (aktive und pausierte; das gewählte immer dabei)
		"projectOptions": func(selected int64) []store.Project {
			list, _ := s.st.Projects(store.ProjectFilter{})
			if selected > 0 {
				for _, p := range list {
					if p.ID == selected {
						return list
					}
				}
				if p, err := s.st.Project(selected); err == nil {
					list = append(list, *p)
				}
			}
			return list
		},
		"docProject": func(kind string, id int64) int64 { return s.st.DocProject(kind, id) },
		// receiptSnippet: Fundstelle der Volltextsuche im Beleg (Treffer in »…«)
		"receiptSnippet": func(id int64, q string) string { return s.st.ReceiptSnippet(id, q) },
		// copyEmails: Cc-Vorbelegung aus den Ansprechpartnern des Kunden; personsWithEmail für die Schnellauswahl
		"copyEmails": func(customerID int64) string { return strings.Join(s.st.CopyEmails(customerID), ", ") },
		"personsWithEmail": func(customerID int64) []store.Person {
			list, _ := s.st.Persons("customer", customerID)
			var out []store.Person
			for _, p := range list {
				if p.Email != "" {
					out = append(out, p)
				}
			}
			return out
		},
		// hasTimesheet: festgeschriebene Rechnung mit gespeichertem Stundennachweis bzw. Entwurf mit abgerechneten Zeiten
		"hasTimesheet": func(invoiceID int64) bool { return s.st.HasTimesheet(invoiceID) },
		"runningTimer": func() *store.TimeEntry {
			e, _ := s.st.RunningTimer()
			return e
		},
		"add":      func(a, b int64) int64 { return a + b },
		"inc":      func(i int) int { return i + 1 },
		"mul":      func(a, b int64) int64 { return a * b },
		"catLabel": func(key string) string { return s.st.CategoryLabel(key) },
		// tenDayYear: Jahr, dem eine Zahlung nach der 10-Tage-Regel zugeordnet werden könnte ("" = nicht im Fenster)
		"tenDayYear": func(paid string) string { y, _ := store.TenDayWindow(paid); return y },
		// categories: aktive eigene Kategorien einer Art; "revenue" = für Rechnungen
		"articles": func() []store.Article {
			list, _ := s.st.Articles(false, "")
			return list
		},
		"categories": func(kind string) []store.Category {
			k := kind
			if kind == "revenue" {
				k = "income"
			}
			list, _ := s.st.Categories(k)
			if kind != "revenue" {
				return list
			}
			var out []store.Category
			for _, c := range list {
				if c.PosKey == store.PosRevenue {
					out = append(out, c)
				}
			}
			return out
		},
		"positions": func(kind string) []store.Position {
			var out []store.Position
			for _, p := range store.Positions {
				if kind == "" || p.Kind == kind {
					out = append(out, p)
				}
			}
			return out
		},
		"ints":         func(v ...int) []int { return v },
		"bytes":        humanBytes,
		"assetVersion": func() string { return assetVersion },
		"appVersion":   buildinfo.String,
		// pct: Anteil a an b als „23 %“
		"pct": func(a, b int64) string {
			if b == 0 {
				return ""
			}
			return fmt.Sprintf("%d %%", (a*100+b/2)/b)
		},
		"initial": func(name string) string {
			for _, r := range name {
				return strings.ToUpper(string(r))
			}
			return "?"
		},
		"seq": func(n int) []int {
			out := make([]int, n)
			for i := range out {
				out[i] = i
			}
			return out
		},
	}
	pages, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return err
	}
	s.tpls = map[string]*template.Template{}
	for _, p := range pages {
		name := strings.TrimSuffix(strings.TrimPrefix(p, "templates/"), ".html")
		if name == "layout" || strings.HasPrefix(name, "_") {
			continue
		}
		// _*.html enthalten gemeinsame Bausteine für alle Seiten
		t, err := template.New(name).Funcs(funcs).ParseFS(templateFS, "templates/layout.html", "templates/_*.html", p)
		if err != nil {
			return fmt.Errorf("Template %s: %w", name, err)
		}
		s.tpls[name] = t
	}
	return nil
}

// docKindLabel benennt die Dokumentart im Versandprotokoll.
func docKindLabel(k string) string {
	switch k {
	case "invoice":
		return "Rechnung"
	case "dunning":
		return "Mahnung"
	case "quote":
		return "Angebot"
	}
	return "Rechnung/Mahnung"
}

func statusLabel(st string) string {
	switch st {
	case "draft":
		return "Entwurf"
	case "open":
		return "offen"
	case "paid":
		return "bezahlt"
	case "cancelled":
		return "storniert"
	case "new":
		return "neu"
	case "matched":
		return "zugeordnet"
	case "ignored":
		return "ignoriert"
	case "outgoing":
		return "Ausgang"
	}
	return st
}

func (s *Server) render(w http.ResponseWriter, rs *reqState, name string, p Page) error {
	t, ok := s.tpls[name]
	if !ok {
		return fmt.Errorf("Template %s fehlt", name)
	}
	if rs != nil {
		p.User = rs.user
		p.CSRF = rs.sess.CSRF
		if rs.sess.Flash != "" {
			p.Flash = rs.sess.Flash
			s.st.SetFlash(rs.sess.TokenHash, "")
		}
		if rs.user != nil && !p.haveUrgent {
			p.Urgent = urgentNotices(s.notices(time.Now()))
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return t.ExecuteTemplate(w, "layout", p)
}

// ---------- kleine Helfer ----------

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound()
	}
	return id, nil
}

func formInt(r *http.Request, key string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue(key)), 10, 64)
	return v
}

func formMoney(r *http.Request, key string) (int64, error) {
	v := strings.TrimSpace(r.FormValue(key))
	if v == "" {
		return 0, nil
	}
	c, err := money.Parse(v, 2)
	if err != nil {
		return 0, badRequest("ungültiger Betrag „" + v + "“: " + err.Error())
	}
	return c, nil
}

func validDate(d string) bool {
	_, err := time.Parse("2006-01-02", d)
	return err == nil
}

func formDate(r *http.Request, key string) string {
	d := strings.TrimSpace(r.FormValue(key))
	if d != "" && !validDate(d) {
		return ""
	}
	return d
}
