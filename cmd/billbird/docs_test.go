package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// Jede Umgebungsvariable, die das Programm liest, muss in docs/konfiguration.md stehen.
func TestEnvVarsDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../docs/konfiguration.md")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`"(ERP_[A-Z0-9_]+)"`)
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen++
			if !strings.Contains(string(doc), "`"+m[1]+"`") {
				t.Errorf("%s (gelesen in %s) fehlt in docs/konfiguration.md", m[1], f)
			}
		}
	}
	if seen < 20 {
		t.Fatalf("nur %d Variablen gefunden – Muster veraltet?", seen)
	}
}

// Links zwischen den Doku-Seiten müssen auf vorhandene Dateien und Überschriften zeigen.
func TestDocLinks(t *testing.T) {
	pages, _ := filepath.Glob("../../docs/*.md")
	pages = append(pages, "../../README.md", "../../SECURITY.md", "../../CONTRIBUTING.md")
	link := regexp.MustCompile(`\]\(([^)\s]+)\)`)
	for _, p := range pages {
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range link.FindAllStringSubmatch(stripCode(string(src)), -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			file, anchor, _ := strings.Cut(target, "#")
			path := p
			if file != "" {
				path = filepath.Join(filepath.Dir(p), file)
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Errorf("%s: Link %q – Datei fehlt", filepath.Base(p), target)
				continue
			}
			if anchor != "" && !hasAnchor(string(body), anchor) {
				t.Errorf("%s: Link %q – Überschrift fehlt", filepath.Base(p), target)
			}
		}
	}
}

func stripCode(s string) string {
	var out []string
	in := false
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			in = !in
			continue
		}
		if !in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// hasAnchor bildet die Anker wie GitHub: Kleinbuchstaben, Satzzeichen weg, Leerzeichen → „-“.
func hasAnchor(md, anchor string) bool {
	for _, l := range strings.Split(stripCode(md), "\n") {
		if !strings.HasPrefix(l, "#") {
			continue
		}
		h := strings.TrimSpace(strings.TrimLeft(l, "#"))
		var b strings.Builder
		for _, r := range strings.ToLower(h) {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
				b.WriteRune(r)
			case r == ' ':
				b.WriteRune('-')
			}
		}
		if b.String() == anchor {
			return true
		}
	}
	return false
}

// Docker Compose liest die .env nur für ${…}-Platzhalter in docker-compose.yml. Eine Variable, die dort nicht
// durchgereicht wird, kommt nie im Container an – Billbird verhält sich dann still so, als fehle sie.
// Deshalb muss jede Variable aus .env.example (und jeder Zugangsschlüssel) in docker-compose.yml stehen.
func TestComposePassesEnvVars(t *testing.T) {
	compose, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile("../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"ERP_STRIPE_KEY": true, "ERP_STRIPE_WEBHOOK_SECRET": true}
	for _, m := range regexp.MustCompile(`(?m)^#?\s*(ERP_[A-Z0-9_]+)=`).FindAllStringSubmatch(string(example), -1) {
		want[m[1]] = true
	}
	for v := range want {
		if !regexp.MustCompile(`(?m)^\s+` + v + `: \$\{` + v + `:-`).Match(compose) {
			t.Errorf("docker-compose.yml reicht %s nicht aus der .env durch (Zeile „%s: ${%s:-}“ fehlt)", v, v, v)
		}
	}
}
