package web

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"billbird/internal/auth"
	"billbird/internal/store"
)

// pageRoutes liest alle Seiten aus server.go, damit neue Seiten automatisch geprüft werden.
func pageRoutes(t *testing.T) (gets, posts []string) {
	t.Helper()
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?:page\(|m\.Handle\()"(GET|POST) (/[^"]*)"`)
	repl := strings.NewReplacer("{id}", "1", "{key}", "software", "{name}", "x.db.gz", "{$}", "")
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		path := repl.Replace(m[2])
		if strings.HasPrefix(path, "/static/") {
			continue
		}
		if m[1] == "GET" {
			gets = append(gets, path)
		} else {
			posts = append(posts, path)
		}
	}
	if len(gets) < 30 || len(posts) < 40 {
		t.Fatalf("zu wenige Routen gefunden: %d GET, %d POST", len(gets), len(posts))
	}
	return gets, posts
}

func noRedirect(c *client) *http.Client {
	return &http.Client{Jar: c.c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func rawPost(t *testing.T, hc *http.Client, base, path string, form url.Values, hdr map[string]string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Ohne Anmeldung ist nichts erreichbar außer Login, Bank-Rückruf und Healthcheck.
func TestSecurityLoginRequired(t *testing.T) {
	st, c := setup(t)
	gets, posts := pageRoutes(t)
	hc := noRedirect(c)
	public := map[string]bool{"/login": true, "/login/2fa": true, "/bank/connect/callback": true}
	for _, p := range gets {
		if public[p] {
			continue
		}
		resp, err := hc.Get(c.base + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
			t.Errorf("GET %s ohne Anmeldung: %d %s", p, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	before := snapshot(t, st)
	for _, p := range posts {
		if p == "/login" || p == "/login/2fa" {
			continue
		}
		if code := rawPost(t, hc, c.base, p, url.Values{"name": {"x"}}, map[string]string{"Origin": c.base}); code != http.StatusUnauthorized {
			t.Errorf("POST %s ohne Anmeldung: %d", p, code)
		}
	}
	if snapshot(t, st) != before {
		t.Error("Daten ohne Anmeldung verändert")
	}
}

// snapshot zählt Datensätze in den wichtigsten Tabellen.
func snapshot(t *testing.T, st *store.Store) string {
	t.Helper()
	cs, _ := st.Customers(true, "")
	is, _ := st.Invoices(store.InvoiceFilter{})
	rs, _ := st.Receipts(store.ReceiptFilter{Limit: -1})
	cats, _ := st.CategoryList()
	return strings.Join([]string{strconv.Itoa(len(cs)), strconv.Itoa(len(is)), strconv.Itoa(len(rs)), strconv.Itoa(len(cats))}, "/")
}

// Jede POST-Seite verlangt das CSRF-Token und gleiche Herkunft.
func TestSecurityCSRFAndOrigin(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	_, posts := pageRoutes(t)
	hc := noRedirect(c)
	before := snapshot(t, st)
	for _, p := range posts {
		if p == "/login" || p == "/login/2fa" || p == "/logout" {
			continue
		}
		if p == "/backup/restore" { // Upload-Formular: eigener Test unten
			continue
		}
		if code := rawPost(t, hc, c.base, p, url.Values{"csrf": {"falsch"}, "name": {"x"}}, map[string]string{"Origin": c.base}); code != http.StatusForbidden {
			t.Errorf("POST %s mit falschem CSRF-Token: %d", p, code)
		}
		if code := rawPost(t, hc, c.base, p, url.Values{"name": {"x"}}, map[string]string{"Origin": c.base}); code != http.StatusForbidden {
			t.Errorf("POST %s ohne CSRF-Token: %d", p, code)
		}
		if code := rawPost(t, hc, c.base, p, url.Values{"csrf": {c.csrf}, "name": {"x"}}, map[string]string{"Origin": "https://boese.example"}); code != http.StatusForbidden {
			t.Errorf("POST %s von fremder Herkunft: %d", p, code)
		}
		if code := rawPost(t, hc, c.base, p, url.Values{"csrf": {c.csrf}, "name": {"x"}}, map[string]string{"Sec-Fetch-Site": "cross-site"}); code != http.StatusForbidden {
			t.Errorf("POST %s cross-site: %d", p, code)
		}
	}
	if snapshot(t, st) != before {
		t.Error("Daten trotz abgelehnter Anfragen verändert")
	}
	// Wiederherstellung (Upload): falsches Token oder Datei vor dem Token → 403
	good := c.csrf
	c.csrf = "falsch"
	if code, _, _ := c.multipart("/backup/restore", url.Values{"password": {"ein-sehr-sicheres-passwort"}, "confirm": {"1"}}, map[string][]byte{"b.db.gz": []byte("x")}); code != http.StatusForbidden {
		t.Errorf("Wiederherstellung mit falschem Token: %d", code)
	}
	c.csrf = good
	// Abmelden ebenfalls nur mit Token
	if code := rawPost(t, hc, c.base, "/logout", url.Values{}, map[string]string{"Origin": c.base}); code != http.StatusForbidden {
		t.Errorf("Logout ohne Token: %d", code)
	}
}

func TestSecurityHeadersAndCookies(t *testing.T) {
	_, c := setup(t)
	login(t, c)
	resp, err := noRedirect(c).Get(c.base + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for h, want := range map[string]string{
		"Content-Security-Policy": "default-src 'self'", "X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY",
		"Referrer-Policy": "same-origin", "Cache-Control": "no-store",
	} {
		if !strings.Contains(resp.Header.Get(h), want) {
			t.Errorf("%s: %q", h, resp.Header.Get(h))
		}
	}
	csp := resp.Header.Get("Content-Security-Policy")
	for _, bad := range []string{"unsafe-inline", "unsafe-eval", "http:", "https:", "*"} {
		if strings.Contains(csp, bad) {
			t.Errorf("CSP erlaubt %s: %s", bad, csp)
		}
	}
	// Sitzungscookie: HttpOnly und SameSite=Strict
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r2, _ := hc.PostForm(c.base+"/login", url.Values{"username": {"admin"}, "password": {"ein-sehr-sicheres-passwort"}})
	r2.Body.Close()
	sc := r2.Header.Get("Set-Cookie")
	if !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Strict") {
		t.Errorf("Cookie: %s", sc)
	}
}

// Nach 5 Fehlversuchen ist der Benutzer 15 Minuten gesperrt – auch mit richtigem Passwort.
func TestSecurityLoginLockout(t *testing.T) {
	_, c := setup(t)
	for i := 0; i < 5; i++ {
		code, _, _ := c.post("/login", url.Values{"username": {"admin"}, "password": {"falsch-falsch-falsch"}})
		if code != http.StatusUnauthorized {
			t.Fatalf("Fehlversuch %d: %d", i, code)
		}
	}
	code, body, _ := c.post("/login", url.Values{"username": {"admin"}, "password": {"ein-sehr-sicheres-passwort"}})
	if code != http.StatusUnauthorized || !strings.Contains(body, "Zu viele Fehlversuche") {
		t.Fatalf("trotz Sperre angemeldet: %d", code)
	}
	// unbekannter Benutzer: gleiche Meldung wie falsches Passwort (keine Benutzer-Aufzählung)
	_, c2 := setup(t)
	_, b1, _ := c2.post("/login", url.Values{"username": {"gibtsnicht"}, "password": {"x"}})
	_, b2, _ := c2.post("/login", url.Values{"username": {"admin"}, "password": {"x"}})
	if !strings.Contains(b1, "Benutzername oder Passwort falsch") || !strings.Contains(b2, "Benutzername oder Passwort falsch") {
		t.Error("Meldungen unterscheiden sich")
	}
}

// Viele Fehlversuche mit anderen Namen dürfen eine bestehende Sperre nicht aufheben.
func TestLimiterOverflowKeepsLocks(t *testing.T) {
	l := newLimiter()
	for i := 0; i < limitUser; i++ {
		l.fail("1.1.1.1", "admin")
	}
	for i := 0; i < limitKeys+100; i++ {
		l.fail("10.0."+string(rune('a'+i%26))+"."+strings.Repeat("x", i%7), "user"+strings.Repeat("y", i%50)+string(rune(i)))
	}
	if !l.blocked("2.2.2.2", "admin") {
		t.Fatal("Sperre durch Überlauf aufgehoben")
	}
}

func TestSecurityTOTP(t *testing.T) {
	st, c := setup(t)
	secret := auth.NewTOTPSecret()
	u, _ := st.UserByName("admin")
	if err := st.SetTOTP(u.ID, secret); err != nil {
		t.Fatal(err)
	}
	hc := noRedirect(c)
	c.get("/login")
	code, _, path := c.post("/login", url.Values{"username": {"admin"}, "password": {"ein-sehr-sicheres-passwort"}})
	if code != 200 || path != "/login/2fa" {
		t.Fatalf("2FA-Schritt: %d %s", code, path)
	}
	// vor dem Code: keine Seite erreichbar
	resp, _ := hc.Get(c.base + "/invoices")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
		t.Fatalf("ohne Code erreichbar: %d", resp.StatusCode)
	}
	if code, _, _ := c.post("/login/2fa", url.Values{"code": {"000000"}}); code != http.StatusUnauthorized {
		t.Fatalf("falscher Code: %d", code)
	}
	good, _ := auth.TOTPCode(secret, time.Now())
	if _, _, path := c.post("/login/2fa", url.Values{"code": {good}}); path != "/" {
		t.Fatalf("richtiger Code: %s", path)
	}
	if code, _ := c.get("/invoices"); code != 200 {
		t.Fatalf("nach 2FA: %d", code)
	}
	// derselbe Code ein zweites Mal (Replay) wird abgelehnt
	jar, _ := cookiejar.New(nil)
	c2 := &client{t: t, base: c.base, c: &http.Client{Jar: jar}}
	c2.get("/login")
	c2.post("/login", url.Values{"username": {"admin"}, "password": {"ein-sehr-sicheres-passwort"}})
	if code, _, _ := c2.post("/login/2fa", url.Values{"code": {good}}); code != http.StatusUnauthorized {
		t.Fatalf("Code wiederverwendet: %d", code)
	}
}

func TestSecurityPasswordChange(t *testing.T) {
	_, c := setup(t)
	login(t, c)
	jar, _ := cookiejar.New(nil)
	other := &client{t: t, base: c.base, c: &http.Client{Jar: jar}}
	login(t, other)
	c.get("/account")
	if _, body, _ := c.post("/account/password", url.Values{"current": {"falsch"}, "new": {"neues-passwort-123"}, "repeat": {"neues-passwort-123"}}); !strings.Contains(body, "Aktuelles Passwort ist falsch") {
		t.Fatal("falsches aktuelles Passwort akzeptiert")
	}
	if _, body, _ := c.post("/account/password", url.Values{"current": {"ein-sehr-sicheres-passwort"}, "new": {"kurz"}, "repeat": {"kurz"}}); !strings.Contains(body, "mindestens 12 Zeichen") {
		t.Fatal("zu kurzes Passwort akzeptiert")
	}
	if _, body, _ := c.post("/account/password", url.Values{"current": {"ein-sehr-sicheres-passwort"}, "new": {"neues-passwort-123"}, "repeat": {"neues-passwort-123"}}); !strings.Contains(body, "Passwort geändert") {
		t.Fatal("Passwort nicht geändert")
	}
	if code, _ := c.get("/invoices"); code != 200 {
		t.Fatal("eigene Sitzung beendet")
	}
	resp, _ := noRedirect(other).Get(other.base + "/invoices")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatal("andere Sitzung nach Passwortänderung noch gültig")
	}
	// Abmelden beendet die Sitzung
	c.post("/logout", nil)
	resp, _ = noRedirect(c).Get(c.base + "/invoices")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatal("nach Abmelden noch angemeldet")
	}
}

func TestSecurityAPIToken(t *testing.T) {
	st, c := setup(t)
	call := func(tok string) int {
		req, _ := http.NewRequest("GET", c.base+"/api/v1/ping", nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if call("") != 401 || call("erp_falsch") != 401 {
		t.Fatal("API ohne gültiges Token erreichbar")
	}
	tok := "erp_" + auth.RandomToken(32)
	if err := st.CreateAPIToken("test", hashToken(tok)); err != nil {
		t.Fatal(err)
	}
	if call(tok) != 200 {
		t.Fatal("gültiges Token abgelehnt")
	}
	toks, _ := st.APITokens()
	st.DeleteAPIToken(toks[0].ID)
	if call(tok) != 401 {
		t.Fatal("gelöschtes Token noch gültig")
	}
	// Sitzungscookie gilt nicht für die API
	login(t, c)
	resp, _ := c.c.Get(c.base + "/api/v1/ping")
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal("API mit Sitzungscookie erreichbar")
	}
	// Durchprobieren von Tokens wird gesperrt
	got429 := false
	for i := 0; i < 30; i++ {
		if call("erp_raten") == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("keine Sperre nach vielen falschen Tokens")
	}
}

// Ausgaben werden maskiert, Suchbegriffe sind keine SQL-Befehle, Pfade bleiben im Backup-Ordner.
func TestSecurityInjection(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	xss := `<script>alert(1)</script>"><img src=x onerror=alert(1)>`
	if err := st.CreateCustomer(&store.Customer{Name: xss, Country: "DE"}); err != nil {
		t.Fatal(err)
	}
	_, body := c.get("/customers")
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "<img src=x") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatal("Kundenname nicht maskiert")
	}
	for _, q := range []string{"' OR 1=1 --", `"; DROP TABLE invoices; --`, "%", "_"} {
		for _, p := range []string{"/customers?q=", "/invoices?q=", "/receipts?q=", "/bank?q="} {
			if code, _ := c.get(p + url.QueryEscape(q)); code != 200 {
				t.Errorf("%s%s: %d", p, q, code)
			}
		}
	}
	if _, err := st.Invoices(store.InvoiceFilter{}); err != nil {
		t.Fatal("Tabelle beschädigt")
	}
	for _, p := range []string{"/backup/files/..%2Ftest.db", "/backup/files/..%2F..%2Fetc%2Fpasswd", "/backup/files/%2Fetc%2Fpasswd", "/backup/files/test.db"} {
		if code, body := c.get(p); code == 200 {
			t.Errorf("%s erreichbar: %.40q", p, body)
		}
	}
}
