package web

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"billbird/internal/store"
)

// baseSettingsForm ist ein vollständiges Einstellungsformular mit den gespeicherten Werten.
func baseSettingsForm(set store.Settings) url.Values {
	return url.Values{"company_name": {set.CompanyName}, "street": {set.Street}, "zip": {set.Zip}, "city": {set.City}, "country": {"DE"},
		"tax_number": {set.TaxNumber}, "iban": {set.IBAN}, "bic": {set.BIC}, "invoice_prefix": {set.InvoicePrefix},
		"number_digits": {"4"}, "payment_days": {"14"}, "customer_prefix": {"K-"}}
}

// Inhaltsblöcke über die Einstellungen: nur mit dem Reiter „Gestaltung“ geändert, Pflichtangaben nicht abschaltbar.
func TestSettingsLayoutBlocks(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	set, _ := st.Settings()
	if _, body := c.get("/settings"); !strings.Contains(body, `name="show_footer" value="1" checked`) || !strings.Contains(body, `href="#gestaltung"`) {
		t.Fatal("Reiter Gestaltung bzw. Inhaltsblöcke fehlen")
	}

	// ohne den Reiter (alter Formularstand) bleibt alles sichtbar
	if _, body, _ := c.post("/settings", baseSettingsForm(set)); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Fatalf("speichern: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.HideHeader || s2.HideFooter || s2.HideSenderLine || s2.HideFooterBank || s2.HideGiroCode {
		t.Fatalf("Blöcke ohne Reiter ausgeblendet: %+v", s2)
	}

	// alle drei Stellen für Name und Anschrift aus: abgelehnt
	f := baseSettingsForm(set)
	f.Set("layout", "1")
	f.Set("show_footer_bank", "1")
	if _, body, _ := c.post("/settings", f); !strings.Contains(body, "Name und Anschrift deiner Firma müssen auf jeder Rechnung stehen") {
		t.Errorf("unzulässige Kombination: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.HideFooter {
		t.Error("unzulässige Kombination gespeichert")
	}

	// Fußzeile und GiroCode aus, Rest an
	f.Set("show_header", "1")
	f.Set("show_sender_line", "1")
	if _, body, _ := c.post("/settings", f); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Fatalf("speichern: %s", flashOf(body))
	}
	s2, _ := st.Settings()
	if s2.HideHeader || s2.HideSenderLine || !s2.HideFooter || s2.HideFooterBank || !s2.HideGiroCode {
		t.Errorf("gespeichert: header %v sender %v footer %v bank %v giro %v", s2.HideHeader, s2.HideSenderLine, s2.HideFooter, s2.HideFooterBank, s2.HideGiroCode)
	}
	if _, body := c.get("/settings"); !strings.Contains(body, `name="show_footer" value="1" >`) {
		t.Error("Fußzeile im Formular weiter angehakt")
	}
}

func letterheadPNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 240
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// Briefpapier und eigene Schrift über die Einstellungen: prüfen, speichern, in der Vorschau verwenden, entfernen.
func TestFlowDesignAssets(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	_, body := c.get("/settings")
	if !strings.Contains(body, `action="/settings/design/letterhead_first"`) || !strings.Contains(body, "kein Briefpapier") ||
		!strings.Contains(body, `<option value="custom"  disabled>`) {
		t.Fatal("Gestaltung: Formulare fehlen")
	}

	for file, want := range map[string]string{
		"quer.png": "Seitenverhältnis von A4", "vorlage.pdf": "PDF-Dateien gehen nicht", "x.png": "kein lesbares",
	} {
		data := map[string][]byte{"quer.png": letterheadPNG(877, 620), "vorlage.pdf": []byte("%PDF-1.7"), "x.png": []byte("kein Bild")}[file]
		if _, body, _ := c.multipart("/settings/design/letterhead_first", nil, map[string][]byte{file: data}); !strings.Contains(flashOf(body), want) {
			t.Errorf("%s: %s", file, flashOf(body))
		}
	}
	if code, _, _ := c.multipart("/settings/design/boese", nil, map[string][]byte{"a.png": letterheadPNG(620, 877)}); code != 404 {
		t.Errorf("unbekannter Name: %d", code)
	}
	_, body, _ = c.multipart("/settings/design/letterhead_first", nil, map[string][]byte{"brief.png": letterheadPNG(620, 877)})
	if !strings.Contains(flashOf(body), "Briefpapier erste Seite gespeichert") || !strings.Contains(body, "620 × 877 Pixel") {
		t.Fatalf("Upload: %s", flashOf(body))
	}
	resp, _ := c.c.Get(c.base + "/settings/design/letterhead_first")
	img, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" || !bytes.HasPrefix(img, []byte{0xFF, 0xD8}) {
		t.Errorf("Vorschau: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if code, _ := c.get("/settings/design/font_regular"); code != 404 {
		t.Errorf("Schrift als Bild abrufbar: %d", code)
	}

	// Schrift: eigene nur nach Upload wählbar
	set, _ := st.Settings()
	f := baseSettingsForm(set)
	for k, v := range map[string]string{"layout": "1", "show_header": "1", "show_sender_line": "1", "show_footer": "1", "font": "custom"} {
		f.Set(k, v)
	}
	if _, body, _ := c.post("/settings", f); !strings.Contains(body, "Bitte zuerst eine eigene Schrift (normal) hochladen") {
		t.Errorf("eigene Schrift ohne Upload: %s", flashOf(body))
	}
	if _, body, _ := c.multipart("/settings/design/font_regular", nil, map[string][]byte{"x.otf": append([]byte("OTTO"), goregular.TTF[4:]...)}); !strings.Contains(flashOf(body), "Nur TrueType") {
		t.Errorf("OTF: %s", flashOf(body))
	}
	_, body, _ = c.multipart("/settings/design/font_regular", nil, map[string][]byte{"go.ttf": goregular.TTF})
	if !strings.Contains(flashOf(body), "Schrift normal gespeichert") || !strings.Contains(body, "Go Regular") {
		t.Fatalf("Schrift: %s", flashOf(body))
	}
	if _, body, _ := c.post("/settings", f); !strings.Contains(body, "Einstellungen gespeichert") {
		t.Fatalf("eigene Schrift wählen: %s", flashOf(body))
	}
	if s2, _ := st.Settings(); s2.Font != "custom" {
		t.Errorf("Schrift: %q", s2.Font)
	}
	f.Set("font", "comic")
	if _, body, _ := c.post("/settings", f); !strings.Contains(body, "unbekannte Auswahl") {
		t.Error("unbekannte Schrift angenommen")
	}

	// Vorschau eines Entwurfs enthält das Briefpapier
	c.post("/customers", url.Values{"name": {"Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.post("/invoices", url.Values{"customer_id": {"1"}, "item_desc": {"X"}, "item_qty": {"1"}, "item_price": {"10"}, "item_rate": {"19"}})
	resp, _ = c.c.Get(c.base + "/invoices/1/pdf")
	pdf, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(pdf, []byte("/Filter /DCTDecode")) || !bytes.Contains(pdf, []byte("/Width 620")) {
		t.Error("Vorschau ohne Briefpapier")
	}
	// festgeschriebene Rechnung ebenfalls (PDF/A)
	c.post("/invoices/1/finalize", nil)
	if pdf, _, err := st.Documents(1); err != nil || !bytes.Contains(pdf, []byte("/Width 620")) {
		t.Errorf("festgeschriebene Rechnung ohne Briefpapier: %v", err)
	}

	// Sicherheit: ohne Anmeldung kein Abruf, falsches CSRF-Token
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	resp, err := anon.Get(c.base + "/settings/design/letterhead_first")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Request.URL.Path != "/login" || bytes.HasPrefix(got, []byte{0xFF, 0xD8}) {
		t.Error("Briefpapier ohne Anmeldung abrufbar")
	}
	if code, _, _ := c.post("/settings/design/letterhead_first/delete", url.Values{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}

	// entfernen; mit gewählter eigener Schrift gilt danach die Standardschrift
	c.get("/settings")
	if _, body, _ := c.post("/settings/design/letterhead_first/delete", nil); !strings.Contains(flashOf(body), "Briefpapier erste Seite entfernt") {
		t.Errorf("Entfernen: %s", flashOf(body))
	}
	if _, body, _ := c.post("/settings/design/font_regular/delete", nil); !strings.Contains(flashOf(body), "nutzen Dokumente die Standardschrift") {
		t.Errorf("Schrift entfernen: %s", flashOf(body))
	}
	if d, _ := st.DesignInfo(); d.LetterFirst != nil || d.FontRegular != nil {
		t.Error("nicht entfernt")
	}
	if logs, _ := st.AuditLog(50); !strings.Contains(fmt.Sprint(logs), "gestaltung gespeichert") || !strings.Contains(fmt.Sprint(logs), "gestaltung entfernt") {
		t.Error("nicht protokolliert")
	}
}
