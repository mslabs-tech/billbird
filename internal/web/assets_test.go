package web

import (
	"io"
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// Alles, was der Browser lädt, kommt vom eigenen Server (Datenschutz, CSP):
// keine fremden Schriften, Stylesheets, Skripte oder Bilder.
func TestAssetsLocalOnly(t *testing.T) {
	external := regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?(https?:)?//|url\(\s*["']?(https?:)?//|@import`)
	check := func(fsys fs.FS, root string) {
		fs.WalkDir(fsys, root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".html") || strings.HasSuffix(path, ".css") || strings.HasSuffix(path, ".js")) {
				return err
			}
			b, _ := fs.ReadFile(fsys, path)
			if m := external.Find(b); m != nil {
				t.Errorf("%s lädt etwas von außen: %s", path, m)
			}
			return nil
		})
	}
	check(templateFS, "templates")
	check(staticFS, "static")
}

// Jedes in den Vorlagen verwendete Icon muss in der Sprite-Datei stehen.
func TestIconsInSprite(t *testing.T) {
	sprite, err := fs.ReadFile(staticFS, "static/icons.svg")
	if err != nil {
		t.Fatal(err)
	}
	used := regexp.MustCompile(`template "icon" "([a-z0-9-]+)"`)
	fs.WalkDir(templateFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := fs.ReadFile(templateFS, path)
		for _, m := range used.FindAllSubmatch(b, -1) {
			if !strings.Contains(string(sprite), `id="i-`+string(m[1])+`"`) {
				t.Errorf("%s: Icon %q fehlt in static/icons.svg", path, m[1])
			}
		}
		return nil
	})
	// Icons, die im Go-Code gesetzt werden (Delta-Anzeige)
	for _, name := range []string{"trending-up", "trending-down", "arrow-right"} {
		if !strings.Contains(string(sprite), `id="i-`+name+`"`) {
			t.Errorf("Icon %q fehlt in static/icons.svg", name)
		}
	}
}

// Das Programmlogo kommt als SVG vom eigenen Server und steht in Seitenleiste, Anmeldung und als Favicon.
func TestBrandLogo(t *testing.T) {
	_, c := setup(t)
	resp, err := c.c.Get(c.base + "/static/logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/svg+xml") || !strings.Contains(string(b), "<title>Billbird</title>") {
		t.Fatalf("logo.svg: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	_, body := c.get("/login")
	if !strings.Contains(body, `<title>Anmelden · Billbird</title>`) || !strings.Contains(body, `rel="icon" type="image/svg+xml" href="/static/logo.svg`) ||
		!strings.Contains(body, `class="auth-brand"><img src="/static/logo.svg`) {
		t.Errorf("Anmeldeseite ohne Logo/Namen")
	}
	login(t, c)
	if _, body := c.get("/"); !strings.Contains(body, `<img class="brand-mark" src="/static/logo.svg`) {
		t.Errorf("Seitenleiste ohne Logo")
	}
}

// Keine Stylesheet-Regel darf Text als Ersatzlogo erzeugen (früher stand per ::before ein „e“ vor dem echten Logo).
// Erzeugter Inhalt ist nur leer (Deko-Formen) oder ein Aufzählungszeichen.
func TestCSSNoGeneratedText(t *testing.T) {
	css, err := fs.ReadFile(staticFS, "static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{`""`: true, `"• "`: true}
	for _, m := range regexp.MustCompile(`content:\s*("[^"]*"|'[^']*')`).FindAllStringSubmatch(string(css), -1) {
		if !allowed[m[1]] {
			t.Errorf("app.css erzeugt Text per content: %s", m[1])
		}
	}
}
