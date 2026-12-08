package web

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

func TestFlowLogo(t *testing.T) {
	st, c := setup(t)
	login(t, c)
	img := image.NewNRGBA(image.Rect(0, 0, 200, 80))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.SetNRGBA(0, 0, color.NRGBA{A: 255})
	var b bytes.Buffer
	png.Encode(&b, img)

	_, body := c.get("/settings")
	if !strings.Contains(body, "Noch kein Logo") || !strings.Contains(body, `enctype="multipart/form-data"`) {
		t.Fatal("Upload-Formular fehlt")
	}
	if code, _ := c.get("/settings/logo.png"); code != 404 {
		t.Errorf("Logo ohne Upload: %d", code)
	}
	// ungültig: kein Bild
	_, body, _ = c.multipart("/settings/logo", nil, map[string][]byte{"logo.png": []byte("kein Bild")})
	if !strings.Contains(body, "kein lesbares") {
		t.Errorf("kein Bild: %s", flashOf(body))
	}
	// gültig
	_, body, path := c.multipart("/settings/logo", nil, map[string][]byte{"logo.png": b.Bytes()})
	if path != "/settings" || !strings.Contains(body, "Logo gespeichert") || !strings.Contains(body, "200 × 80 Pixel") {
		t.Fatalf("Upload: %s %s", path, flashOf(body))
	}
	resp, _ := c.c.Get(c.base + "/settings/logo.png")
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Errorf("Anzeige: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// Rechnungsvorschau enthält das Logo
	c.post("/customers", map[string][]string{"name": {"Kunde"}, "street": {"Weg 1"}, "zip": {"10115"}, "city": {"Berlin"}})
	c.post("/invoices", map[string][]string{"customer_id": {"1"}, "item_desc": {"X"}, "item_qty": {"1"}, "item_price": {"10"}, "item_rate": {"19"}})
	resp, _ = c.c.Get(c.base + "/invoices/1/pdf")
	pdf, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(pdf, []byte("/Width 200")) {
		t.Error("Rechnung ohne Logo")
	}

	// Sicherheit: falsches CSRF-Token, ohne Anmeldung
	if code, _, _ := c.post("/settings/logo/delete", map[string][]string{"csrf": {"falsch"}}); code != 403 {
		t.Errorf("ohne CSRF: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	anon := &http.Client{Jar: jar}
	resp, err := anon.Get(c.base + "/settings/logo.png")
	if err != nil {
		t.Fatal(err)
	}
	got, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Request.URL.Path != "/login" || bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Error("Logo ohne Anmeldung abrufbar")
	}
	if s, _ := st.Settings(); s.Logo == nil {
		t.Fatal("Logo durch Angriff gelöscht")
	}

	// entfernen
	c.get("/settings")
	_, body, _ = c.post("/settings/logo/delete", nil)
	if s, _ := st.Settings(); s.Logo != nil || !strings.Contains(body, "Logo entfernt") {
		t.Errorf("Entfernen: %s", flashOf(body))
	}
}
