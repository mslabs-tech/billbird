package web

import (
	"strings"
	"testing"
)

// Mobile Bedienung: Menü-Knopf, beschriftete Positionsfelder (Kartenansicht), Kamera-Feld für Belege.
func TestMobileMarkup(t *testing.T) {
	_, c := setup(t)
	login(t, c)
	_, body := c.get("/invoices/new")
	for _, want := range []string{`class="icon-btn nav-toggle" aria-controls="main-nav" aria-expanded="false"`, `id="main-nav"`,
		`data-label="Menge"`, `data-label="Gesamt"`, `aria-label="Position entfernen"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Rechnungsformular: %q fehlt", want)
		}
	}
	for _, p := range []string{"/receipts", "/receipts/new"} {
		if _, body := c.get(p); !strings.Contains(body, `capture="environment"`) {
			t.Errorf("%s: Kamera-Feld fehlt", p)
		}
	}
	_, css := c.get("/static/app.css")
	for _, want := range []string{".nav-toggle", "table.items td[data-label]::before", "table.list.bank tr", ".camera-only", "font-size: 16px"} {
		if !strings.Contains(css, want) {
			t.Errorf("CSS: %q fehlt", want)
		}
	}
}
