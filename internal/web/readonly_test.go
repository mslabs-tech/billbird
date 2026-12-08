package web

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"billbird/internal/auth"
	"billbird/internal/store"
)

// readerClient legt einen Benutzer mit Lesezugang an und meldet ihn in einem eigenen Client an.
func readerClient(t *testing.T, st *store.Store, admin *client) *client {
	t.Helper()
	h, _ := auth.HashPassword("leser-passwort-12345")
	if err := st.CreateUserRole("stb", h, store.RoleReader); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, base: admin.base, c: &http.Client{Jar: jar}, app: admin.app}
	if _, _, path := c.post("/login", url.Values{"username": {"stb"}, "password": {"leser-passwort-12345"}}); path != "/" {
		t.Fatalf("Login Leser: %s", path)
	}
	c.get("/")
	return c
}

// Lesezugang: jede Seite ansehen, aber keine Änderung – auf allen Routen, auch neuen (aus server.go gelesen).
func TestSecurityReaderCannotWrite(t *testing.T) {
	st, admin := setup(t)
	login(t, admin)
	admin.post("/customers", url.Values{"name": {"Kunde A"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	_, _, path := admin.post("/invoices", url.Values{"customer_id": {"1"}, "item_desc": {"Leistung"}, "item_qty": {"1"},
		"item_price": {"100"}, "item_rate": {"19"}})
	var id int64
	fmt.Sscanf(path, "/invoices/%d", &id)
	admin.post(fmt.Sprintf("/invoices/%d/finalize", id), nil)

	c := readerClient(t, st, admin)
	gets, posts := pageRoutes(t)
	hc := noRedirect(c)
	denied := map[string]bool{"/backup": true, "/backup/files/x.db.gz": true, "/bank/connect": true}
	for _, p := range gets {
		if p == "/login" || p == "/login/2fa" || p == "/bank/connect/callback" {
			continue
		}
		resp, err := hc.Get(c.base + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if denied[p] {
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("GET %s als Leser: %d, erwartet 403", p, resp.StatusCode)
			}
		} else if resp.StatusCode == http.StatusForbidden || resp.StatusCode >= 500 {
			t.Errorf("GET %s als Leser: %d", p, resp.StatusCode)
		}
	}

	before := snapshot(t, st)
	allowed := map[string]bool{"/login": true, "/login/2fa": true, "/logout": true, "/account/password": true,
		"/account/totp/setup": true, "/account/totp/enable": true, "/account/totp/disable": true, "/stripe/webhook": true}
	for _, p := range posts {
		if allowed[p] {
			continue
		}
		code := rawPost(t, hc, c.base, p, url.Values{"csrf": {c.csrf}, "name": {"x"}, "customer_id": {"1"}}, map[string]string{"Origin": c.base})
		if code != http.StatusForbidden {
			t.Errorf("POST %s als Leser: %d, erwartet 403", p, code)
		}
	}
	if code, _, _ := c.multipart("/backup/restore", url.Values{"password": {"leser-passwort-12345"}, "confirm": {"1"}},
		map[string][]byte{"b.db.gz": []byte("x")}); code != http.StatusForbidden {
		t.Errorf("Wiederherstellung als Leser: %d", code)
	}
	// abgelehnt wegen der Rolle, nicht wegen des Tokens
	if code, body, _ := c.post("/customers", url.Values{"name": {"Neu"}}); code != http.StatusForbidden || !strings.Contains(body, "Nur Lesezugriff") {
		t.Errorf("Ablehnung: %d %s", code, body)
	}
	if snapshot(t, st) != before {
		t.Error("Daten durch Leser verändert")
	}
	inv, _ := st.Invoice(id)
	if inv.Status != "open" {
		t.Errorf("Rechnung verändert: %s", inv.Status)
	}
}

// Was ein Leser sieht und darf: Hinweis, keine Datensicherung im Menü, kein API-Token, eigenes Passwort, Exporte.
func TestReaderView(t *testing.T) {
	st, admin := setup(t)
	login(t, admin)
	c := readerClient(t, st, admin)
	_, body := c.get("/invoices")
	if !strings.Contains(body, `class="app readonly"`) || !strings.Contains(body, "Lesezugang") || strings.Contains(body, `href="/backup"`) {
		t.Error("Layout für Leser")
	}
	if _, body := admin.get("/invoices"); strings.Contains(body, "readonly") || !strings.Contains(body, `href="/backup"`) {
		t.Error("Layout für Admin")
	}
	_, body = c.get("/account")
	if strings.Contains(body, "Token erzeugen") || !strings.Contains(body, `action="/account/password" class="card ro-ok"`) {
		t.Error("Kontoseite für Leser")
	}
	for _, p := range []string{"/gobd/export?jahr=2026", "/invoices/export.csv", "/reports/euer.csv", "/receipts/export.csv"} {
		if code, _, _ := c.getPath(p); code != 200 {
			t.Errorf("Export %s als Leser: %d", p, code)
		}
	}
	// eigenes Passwort ändern geht
	_, body, _ = c.post("/account/password", url.Values{"current": {"leser-passwort-12345"}, "new": {"neues-leser-passwort-1"}, "repeat": {"neues-leser-passwort-1"}})
	u, _ := st.UserByName("stb")
	if !auth.VerifyPassword("neues-leser-passwort-1", u.PasswordHash) {
		t.Errorf("Passwort nicht geändert: %s", flashOf(body))
	}
}

// Rolle wird bei jeder Anfrage neu gelesen: wird ein Admin zum Leser, gilt das sofort.
func TestReaderRoleChangeImmediate(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	h, _ := auth.HashPassword("zweiter-admin-passwort")
	st.CreateUser("chef", h)
	u, _ := st.UserByName("admin")
	if err := st.SetRole(u.ID, store.RoleReader); err != nil {
		t.Fatal(err)
	}
	if code := rawPost(t, noRedirect(c), c.base, "/customers", url.Values{"csrf": {c.csrf}, "name": {"x"}}, map[string]string{"Origin": c.base}); code != http.StatusForbidden {
		t.Errorf("nach Rollenwechsel: %d", code)
	}
}
