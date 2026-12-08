package invoice

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"

	"billbird/internal/store"
)

func letterhead(t *testing.T, c color.Color) *store.DesignAsset {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 620, 877))
	for i := 0; i < len(img.Pix); i += 4 {
		r, g, b, _ := c.RGBA()
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = uint8(r>>8), uint8(g>>8), uint8(b>>8), 255
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	a, err := store.NormalizeLetterhead(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestFonts(t *testing.T) {
	_, s := sample()
	check := func(what string, s store.Settings, reg, bold []byte) {
		t.Helper()
		r, b := Fonts(s)
		if !bytes.Equal(r, reg) || !bytes.Equal(b, bold) {
			t.Errorf("%s: falsche Schrift", what)
		}
	}
	check("Standard", s, goregular.TTF, gobold.TTF)
	s.Font = "mono"
	check("Go Mono", s, gomono.TTF, gomonobold.TTF)
	s.Font = "custom"
	check("eigene ohne Upload → Standard", s, goregular.TTF, gobold.TTF)
	s.Design = &store.Design{FontRegular: &store.DesignAsset{Data: gomono.TTF}}
	check("eigene ohne fett", s, gomono.TTF, gomono.TTF)
	s.Design.FontBold = &store.DesignAsset{Data: gomonobold.TTF}
	check("eigene mit fett", s, gomono.TTF, gomonobold.TTF)
	s.Font = ""
	check("hochgeladen, aber nicht gewählt", s, goregular.TTF, gobold.TTF)

	for _, f := range [][]byte{goregular.TTF, gomono.TTF} {
		if err := CheckFontPDF(f); err != nil {
			t.Errorf("Go-Schrift: %v", err)
		}
	}
	// kaputte Dateien dürfen nicht abstürzen (sie fängt vorher store.CheckFont ab)
	for _, f := range [][]byte{nil, []byte("keine Schrift"), goregular.TTF[:5000]} {
		_ = CheckFontPDF(f)
	}
}

// Briefpapier: erste Seite und Folgeseiten als Bild; mit eigener Schrift bleibt das Ergebnis ein gültiges PDF/A.
func TestLetterheadAndFont(t *testing.T) {
	inv, s := sample()
	inv.FinalizedAt = "2026-12-07T10:00:00+01:00"
	count := func(pdf []byte) int { return bytes.Count(pdf, []byte("/Filter /DCTDecode")) }
	raw, err := renderPDF(inv, s, false, nil)
	if err != nil || count(raw) != 0 {
		t.Fatalf("ohne Briefpapier: %d %v", count(raw), err)
	}
	s.Design = &store.Design{LetterFirst: letterhead(t, color.RGBA{R: 230, G: 240, B: 255, A: 255})}
	if raw, _ = renderPDF(inv, s, false, nil); count(raw) != 1 {
		t.Errorf("erste Seite: %d Bilder", count(raw))
	}
	// zweiseitige Rechnung: Folgeseiten-Bild wird eingebettet, wenn vorhanden
	long := *inv
	long.Items = nil
	for i := 0; i < 40; i++ {
		long.Items = append(long.Items, store.Item{Description: "Leistung", QtyMilli: 1000, Unit: "Std.", PriceCents: 100, RateBP: 1900})
	}
	long.Recalc()
	if !strings.Contains(pdfText(t, &long, s), "Seite 2 von") {
		t.Fatal("Rechnung nicht zweiseitig")
	}
	if raw, _ = renderPDF(&long, s, false, nil); count(raw) != 1 {
		t.Errorf("zwei Seiten, nur erstes Briefpapier: %d Bilder", count(raw))
	}
	s.Design.LetterFollow = letterhead(t, color.RGBA{R: 255, G: 245, B: 230, A: 255})
	if raw, _ = renderPDF(&long, s, false, nil); count(raw) != 2 {
		t.Errorf("mit Folgeseiten: %d Bilder", count(raw))
	}

	// eigene Schrift (hier Go Mono als „hochgeladene“ Datei) ändert das PDF
	plain, _ := renderPDF(inv, s, false, nil)
	s.Font = "custom"
	s.Design.FontRegular = &store.DesignAsset{Data: gomono.TTF}
	custom, _ := renderPDF(inv, s, false, nil)
	if bytes.Equal(plain, custom) {
		t.Error("eigene Schrift ohne Wirkung")
	}
	mustContain(t, "Pflichtangaben mit eigener Schrift", pdfText(t, inv, s), "RE-2026-0042", "Gesamtbetrag", "990,42 €")

	// PDF/A-3b mit E-Rechnung entsteht weiterhin
	pdf, _, err := Render(inv, s)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-1.7")) || !bytes.Contains(pdf, []byte("factur-x.xml")) {
		t.Fatalf("PDF/A: %v", err)
	}
}
