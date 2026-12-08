package web

import (
	"encoding/base64"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"billbird/internal/auth"
	"billbird/internal/store"
)

func hashToken(t string) string    { return auth.HashToken(t) }
func secureEqual(a, b string) bool { return a != "" && auth.Equal(a, b) }

// ---------- Sperre nach Fehlversuchen ----------

type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{hits: map[string][]time.Time{}} }

const (
	limitWindow = 15 * time.Minute
	limitIP     = 10 // Fehlversuche je IP im Zeitfenster
	limitUser   = 5  // Fehlversuche je Benutzername im Zeitfenster
	limitKeys   = 10000
)

func (l *limiter) recent(key string) []time.Time {
	cut := time.Now().Add(-limitWindow)
	var keep []time.Time
	for _, t := range l.hits[key] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = keep
	}
	return keep
}

func (l *limiter) blocked(ip, user string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent("ip:"+ip)) >= limitIP || (user != "" && len(l.recent("u:"+strings.ToLower(user))) >= limitUser)
}

func (l *limiter) fail(ip, user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.hits["ip:"+ip] = append(l.recent("ip:"+ip), now)
	if user != "" {
		k := "u:" + strings.ToLower(user)
		l.hits[k] = append(l.recent(k), now)
	}
	if len(l.hits) > limitKeys {
		// Speicher begrenzen, ohne bestehende Sperren aufzuheben: nur Abgelaufenes
		// entfernen. Alles andere läuft spätestens nach limitWindow von selbst aus.
		for k := range l.hits {
			l.recent(k)
		}
	}
}

func (l *limiter) reset(user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, "u:"+strings.ToLower(user))
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1]) // vom eigenen Proxy angehängt
		}
		if xr := r.Header.Get("X-Real-IP"); xr != "" {
			return xr
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---------- Anmeldung ----------

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.cfg.SecureCookies, SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) startSession(w http.ResponseWriter, userID int64, mfaOK bool) error {
	token := auth.RandomToken(32)
	if err := s.st.CreateSession(hashToken(token), userID, auth.RandomToken(24), mfaOK, s.cfg.SessionTTL); err != nil {
		return err
	}
	s.setSessionCookie(w, token, int(s.cfg.SessionTTL.Seconds()))
	return nil
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if rs, ok := s.session(r); ok && rs.sess.MFAOK {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, nil, "login", Page{Title: "Anmelden"})
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	ip := s.clientIP(r)
	name := strings.TrimSpace(r.PostFormValue("username"))
	pw := r.PostFormValue("password")
	fail := func(msg string) {
		w.WriteHeader(http.StatusUnauthorized)
		s.render(w, nil, "login", Page{Title: "Anmelden", Error: msg, Data: name})
	}
	if s.limiter.blocked(ip, name) {
		slog.Warn("login gesperrt", "ip", ip, "user", name)
		fail("Zu viele Fehlversuche. Bitte in 15 Minuten erneut versuchen.")
		return
	}
	u, err := s.st.UserByName(name)
	if err != nil {
		auth.BurnTime(pw)
	}
	if err != nil || !auth.VerifyPassword(pw, u.PasswordHash) {
		s.limiter.fail(ip, name)
		slog.Warn("login fehlgeschlagen", "ip", ip, "user", name)
		fail("Benutzername oder Passwort falsch.")
		return
	}
	if err := s.startSession(w, u.ID, !u.HasTOTP()); err != nil {
		http.Error(w, "Interner Fehler", 500)
		return
	}
	if u.HasTOTP() {
		http.Redirect(w, r, "/login/2fa", http.StatusSeeOther)
		return
	}
	s.limiter.reset(name)
	s.st.Audit(u.Username, "login", "", 0, ip)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) mfaPage(w http.ResponseWriter, r *http.Request) {
	rs, ok := s.session(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if rs.sess.MFAOK {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, nil, "mfa", Page{Title: "Zwei-Faktor-Code", CSRF: rs.sess.CSRF})
}

func (s *Server) mfaSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	rs, ok := s.session(r)
	if !ok || rs.sess.MFAOK || !secureEqual(r.PostFormValue("csrf"), rs.sess.CSRF) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	ip := s.clientIP(r)
	if s.limiter.blocked(ip, rs.user.Username) {
		s.st.DeleteSession(rs.sess.TokenHash)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	step, ok := auth.VerifyTOTP(rs.user.TOTPSecret, r.PostFormValue("code"), time.Now(), rs.user.TOTPLastStep)
	if !ok {
		s.limiter.fail(ip, rs.user.Username)
		w.WriteHeader(http.StatusUnauthorized)
		s.render(w, nil, "mfa", Page{Title: "Zwei-Faktor-Code", CSRF: rs.sess.CSRF, Error: "Code ungültig."})
		return
	}
	s.st.SetTOTPLastStep(rs.user.ID, step)
	// Neue Sitzung ausstellen, damit das Vor-2FA-Token wertlos wird.
	s.st.DeleteSession(rs.sess.TokenHash)
	if err := s.startSession(w, rs.user.ID, true); err != nil {
		http.Error(w, "Interner Fehler", 500)
		return
	}
	s.limiter.reset(rs.user.Username)
	s.st.Audit(rs.user.Username, "login", "", 0, ip+" (2FA)")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	s.st.DeleteSession(rs.sess.TokenHash)
	s.setSessionCookie(w, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
	return nil
}

// ---------- Konto: Passwort, 2FA, API-Token ----------

type accountData struct {
	Tokens     []store.APIToken
	NewToken   string
	TOTPSecret string
	TOTPQR     template.URL
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	return s.renderAccount(w, rs, accountData{}, "")
}

func (s *Server) renderAccount(w http.ResponseWriter, rs *reqState, d accountData, errMsg string) error {
	toks, err := s.st.APITokens()
	if err != nil {
		return err
	}
	d.Tokens = toks
	return s.render(w, rs, "account", Page{Title: "Konto & Sicherheit", Nav: "account", Data: d, Error: errMsg})
}

func (s *Server) accountPassword(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	if !auth.VerifyPassword(r.FormValue("current"), rs.user.PasswordHash) {
		return s.renderAccount(w, rs, accountData{}, "Aktuelles Passwort ist falsch.")
	}
	if r.FormValue("new") != r.FormValue("repeat") {
		return s.renderAccount(w, rs, accountData{}, "Die neuen Passwörter stimmen nicht überein.")
	}
	h, err := auth.HashPassword(r.FormValue("new"))
	if err != nil {
		return s.renderAccount(w, rs, accountData{}, err.Error())
	}
	if err := s.st.SetPassword(rs.user.ID, h); err != nil {
		return err
	}
	s.st.DeleteUserSessions(rs.user.ID, rs.sess.TokenHash)
	s.st.Audit(rs.user.Username, "passwort geändert", "", 0, "")
	return s.redirect(w, r, rs, "/account", "Passwort geändert. Alle anderen Sitzungen wurden abgemeldet.")
}

func (s *Server) totpSetup(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	secret := auth.NewTOTPSecret()
	uri := auth.TOTPURI(s.cfg.Issuer, rs.user.Username, secret)
	d := accountData{TOTPSecret: secret}
	if code, err := qr.Encode(uri, qr.M); err == nil {
		d.TOTPQR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()))
	}
	return s.renderAccount(w, rs, d, "")
}

func (s *Server) totpEnable(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	secret := strings.TrimSpace(r.FormValue("secret"))
	step, ok := auth.VerifyTOTP(secret, r.FormValue("code"), time.Now(), 0)
	if !ok {
		d := accountData{TOTPSecret: secret}
		if code, err := qr.Encode(auth.TOTPURI(s.cfg.Issuer, rs.user.Username, secret), qr.M); err == nil {
			d.TOTPQR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()))
		}
		return s.renderAccount(w, rs, d, "Code ungültig – bitte erneut versuchen.")
	}
	if err := s.st.SetTOTP(rs.user.ID, secret); err != nil {
		return err
	}
	s.st.SetTOTPLastStep(rs.user.ID, step)
	s.st.DeleteUserSessions(rs.user.ID, rs.sess.TokenHash)
	s.st.Audit(rs.user.Username, "2FA aktiviert", "", 0, "")
	return s.redirect(w, r, rs, "/account", "Zwei-Faktor-Anmeldung ist aktiv.")
}

func (s *Server) totpDisable(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	if !auth.VerifyPassword(r.FormValue("current"), rs.user.PasswordHash) {
		return s.renderAccount(w, rs, accountData{}, "Passwort ist falsch.")
	}
	if err := s.st.SetTOTP(rs.user.ID, ""); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "2FA deaktiviert", "", 0, "")
	return s.redirect(w, r, rs, "/account", "Zwei-Faktor-Anmeldung deaktiviert.")
}

func (s *Server) tokenCreate(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		return s.renderAccount(w, rs, accountData{}, "Bitte einen Namen für das Token angeben.")
	}
	token := "erp_" + auth.RandomToken(32)
	if err := s.st.CreateAPIToken(name, hashToken(token)); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "API-Token erstellt", "api_token", 0, name)
	return s.renderAccount(w, rs, accountData{NewToken: token}, "")
}

func (s *Server) tokenDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteAPIToken(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "API-Token gelöscht", "api_token", id, "")
	return s.redirect(w, r, rs, "/account", fmt.Sprintf("Token %d gelöscht.", id))
}
