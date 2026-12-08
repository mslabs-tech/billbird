package store

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func testImage(w, h int, alpha uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: 40, B: uint8(y), A: alpha})
		}
	}
	return img
}

func encPNG(img image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// pngHeader baut nur Signatur und IHDR – genug für DecodeConfig, ohne Pixel.
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	binary.Write(&b, binary.BigEndian, uint32(13))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// Byte 24: Bittiefe, 25: Farbtyp (2 = RGB, 6 = RGBA), 28: Interlace.
func pngInfo(t *testing.T, b []byte) (depth, ctype, interlace byte) {
	t.Helper()
	if !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) || len(b) < 29 {
		t.Fatal("kein PNG")
	}
	return b[24], b[25], b[28]
}

func TestNormalizeLogo(t *testing.T) {
	// deckend → RGB, 8 Bit, nicht interlaced
	l, err := NormalizeLogo(encPNG(testImage(120, 40, 255)))
	if err != nil {
		t.Fatal(err)
	}
	if d, c, i := pngInfo(t, l.PNG); d != 8 || c != 2 || i != 0 || l.Width != 120 || l.Height != 40 {
		t.Errorf("deckend: Tiefe %d Typ %d Interlace %d %d×%d", d, c, i, l.Width, l.Height)
	}
	// transparent → RGBA
	l, _ = NormalizeLogo(encPNG(testImage(32, 32, 128)))
	if _, c, _ := pngInfo(t, l.PNG); c != 6 {
		t.Errorf("transparent: Farbtyp %d", c)
	}
	// 16 Bit → 8 Bit
	img16 := image.NewNRGBA64(image.Rect(0, 0, 20, 20))
	l, _ = NormalizeLogo(encPNG(img16))
	if d, _, _ := pngInfo(t, l.PNG); d != 8 {
		t.Errorf("16 Bit: Tiefe %d", d)
	}
	// GIF (Palette)
	var g bytes.Buffer
	gif.Encode(&g, testImage(30, 20, 255), nil)
	if l, err := NormalizeLogo(g.Bytes()); err != nil || l.Width != 30 {
		t.Errorf("GIF: %v", err)
	}
	// JPEG mit EXIF-Block (z. B. Standort): Metadaten fallen weg
	var j bytes.Buffer
	jpeg.Encode(&j, testImage(64, 64, 255), nil)
	exif := append([]byte{0xFF, 0xE1, 0, 30}, []byte("Exif\x00\x00GEHEIMER-ORT-52.5N13.4E")...)
	withExif := append(append([]byte{0xFF, 0xD8}, exif...), j.Bytes()[2:]...)
	l, err = NormalizeLogo(withExif)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(l.PNG, []byte("GEHEIMER-ORT")) {
		t.Error("EXIF übernommen")
	}

	for name, data := range map[string][]byte{
		"leer":           nil,
		"kein Bild":      []byte("%PDF-1.7 hallo"),
		"SVG":            []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"zu klein":       encPNG(testImage(15, 100, 255)),
		"zu viele Pixel": pngHeader(5000, 4000),
		"zu groß":        make([]byte, MaxLogoBytes+1),
		"kaputt":         pngHeader(100, 100), // Kopf stimmt, Pixel fehlen
	} {
		if _, err := NormalizeLogo(data); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSaveLogo(t *testing.T) {
	st := openTest(t)
	if s, _ := st.Settings(); s.Logo != nil {
		t.Fatal("Logo ohne Upload")
	}
	if _, err := st.SaveLogo(encPNG(testImage(100, 50, 255))); err != nil {
		t.Fatal(err)
	}
	l2, err := st.SaveLogo(encPNG(testImage(80, 80, 255))) // ersetzt
	if err != nil {
		t.Fatal(err)
	}
	s, err := st.Settings()
	if err != nil || s.Logo == nil || s.Logo.Width != 80 || !bytes.Equal(s.Logo.PNG, l2.PNG) {
		t.Fatalf("geladen: %v %+v", err, s.Logo)
	}
	// das Logo gehört nicht in den Einstellungs-Datensatz (und damit nicht in Absender-Schnappschüsse)
	if err := st.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	var data string
	st.db.QueryRow("SELECT data FROM settings WHERE id = 1").Scan(&data)
	if bytes.Contains([]byte(data), []byte("PNG")) || bytes.Contains([]byte(data), []byte("logo")) {
		t.Errorf("Logo im JSON: %.200s", data)
	}
	var n int
	st.db.QueryRow("SELECT COUNT(*) FROM logo").Scan(&n)
	if n != 1 {
		t.Errorf("%d Logos", n)
	}
	if err := st.DeleteLogo(); err != nil {
		t.Fatal(err)
	}
	if s, _ := st.Settings(); s.Logo != nil {
		t.Error("Logo nach dem Löschen")
	}
}
