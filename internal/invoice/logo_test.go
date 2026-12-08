package invoice

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"billbird/internal/store"
)

func TestLogoSize(t *testing.T) {
	for _, c := range []struct {
		w, h   int
		ww, wh float64
	}{
		{600, 200, 60, 20}, // breit: volle Breite
		{100, 100, 24, 24}, // quadratisch: volle Höhe
		{1000, 100, 60, 6}, // sehr breit
		{100, 400, 6, 24},  // hochkant
		{300, 120, 60, 24}, // genau 2,5 : 1 passt in beide Grenzen
	} {
		w, h := LogoSize(c.w, c.h)
		if math.Abs(w-c.ww) > 1e-9 || math.Abs(h-c.wh) > 1e-9 {
			t.Errorf("%d×%d: %.2f×%.2f, erwartet %.0f×%.0f", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
}

// Logo mit Transparenz in Rechnung, Angebot und Mahnung; Ergebnis bleibt PDF/A-3b.
func TestPDFWithLogo(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 300, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 300; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 90, B: 160, A: uint8((x + y) % 256)})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	logo, err := store.NormalizeLogo(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	inv, s := sample()
	inv.FinalizedAt = "2026-12-07T10:00:00Z"
	plain, _, err := Render(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	s.Logo = logo
	pdf, _, err := Render(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<pdfaid:part>3</pdfaid:part>", "/Subtype /Image", "/SMask", "/Width 300", "/Height 100"} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Errorf("PDF mit Logo ohne %q", want)
		}
	}
	if bytes.Contains(plain, []byte("/Width 300")) {
		t.Error("Logo ohne Einstellung")
	}
	q := &store.Quote{Invoice: *inv}
	q.Kind = "quote"
	qp, err := RenderQuote(q, s)
	if err != nil || !bytes.Contains(qp, []byte("/Width 300")) {
		t.Errorf("Angebot ohne Logo: %v", err)
	}
	d := &store.Dunning{Level: 1, IssueDate: "2026-12-28", DueDate: "2027-01-04", OpenCents: inv.GrossCents, Text: "Bitte zahlen.", CreatedAt: "2026-12-28T09:00:00Z"}
	dp, err := RenderDunning(d, inv, s)
	if err != nil || !bytes.Contains(dp, []byte("/Width 300")) {
		t.Errorf("Mahnung ohne Logo: %v", err)
	}
	if dir := os.Getenv("ERP_SAMPLE_DIR"); dir != "" {
		os.WriteFile(filepath.Join(dir, "sample-logo.pdf"), pdf, 0o644)
	}
}
