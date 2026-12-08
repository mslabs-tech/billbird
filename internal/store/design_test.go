package store

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func pngOf(w, h int, c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestA4Ratio(t *testing.T) {
	for _, c := range []struct {
		w, h int
		ok   bool
	}{
		{2480, 3508, true}, {210, 297, true}, {620, 877, true}, {1240, 1754, true},
		{2480, 3540, true},  // Abweichung 0,92 %
		{2480, 3545, false}, // knapp über 1 %
		{3508, 2480, false}, // quer
		{2550, 3300, false}, // US Letter
	} {
		if got := a4Ratio(c.w, c.h); got != c.ok {
			t.Errorf("a4Ratio(%d, %d) = %v", c.w, c.h, got)
		}
	}
}

func TestNormalizeLetterhead(t *testing.T) {
	// transparentes PNG wird zu JPEG auf weißem Grund
	a, err := NormalizeLetterhead(pngOf(620, 877, color.NRGBA{}))
	if err != nil {
		t.Fatal(err)
	}
	if a.Mime != "image/jpeg" || a.Width != 620 || a.Height != 877 || !bytes.HasPrefix(a.Data, []byte{0xFF, 0xD8}) {
		t.Fatalf("%+v", a.Mime)
	}
	img, err := jpeg.Decode(bytes.NewReader(a.Data))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := img.At(300, 400).RGBA(); r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("Transparenz nicht weiß: %d %d %d", r>>8, g>>8, b>>8)
	}
	for name, data := range map[string][]byte{
		"Seitenverhältnis von A4": pngOf(877, 620, color.White),
		"PDF-Dateien gehen nicht": []byte("%PDF-1.7 ..."),
		"zu klein":                pngOf(300, 424, color.White),
		"kein lesbares":           []byte("kein Bild"),
		"auswählen":               nil,
	} {
		if _, err := NormalizeLetterhead(data); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	big := make([]byte, MaxLetterheadBytes+1)
	copy(big, pngOf(620, 877, color.White))
	if _, err := NormalizeLetterhead(big); err == nil || !strings.Contains(err.Error(), "zu groß") {
		t.Errorf("zu groß: %v", err)
	}
}

// withFsType setzt fsType in der OS/2-Tabelle einer Kopie der Schrift.
func withFsType(t *testing.T, data []byte, v uint16) []byte {
	out := append([]byte(nil), data...)
	n := int(binary.BigEndian.Uint16(out[4:6]))
	for i := 0; i < n; i++ {
		e := 12 + 16*i
		if string(out[e:e+4]) == "OS/2" {
			off := int(binary.BigEndian.Uint32(out[e+8 : e+12]))
			binary.BigEndian.PutUint16(out[off+8:off+10], v)
			return out
		}
	}
	t.Fatal("OS/2 fehlt")
	return nil
}

func TestCheckFont(t *testing.T) {
	for _, f := range [][]byte{goregular.TTF, gomono.TTF} {
		name, err := CheckFont(f)
		if err != nil || !strings.HasPrefix(name, "Go") {
			t.Errorf("Go-Schrift abgelehnt: %q %v", name, err)
		}
	}
	if v, ok := os2FsType(goregular.TTF); !ok || v&0x0002 != 0 {
		t.Fatalf("fsType der Go-Schrift: %x %v", v, ok)
	}
	for name, data := range map[string][]byte{
		"erlaubt kein Einbetten (restricted)": withFsType(t, goregular.TTF, 0x0002),
		"erlaubt kein Einbetten (bitmap)":     withFsType(t, goregular.TTF, 0x0200),
		"Nur TrueType (otf)":                  append([]byte("OTTO"), goregular.TTF[4:]...),
		"Nur TrueType (woff)":                 append([]byte("wOFF"), goregular.TTF[4:]...),
		"nicht lesbar":                        goregular.TTF[:200],
		"auswählen":                           nil,
	} {
		if _, err := CheckFont(data); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	// erlaubte Einbettungsstufen: installierbar (0), nur Vorschau/Druck (4), bearbeitbar (8)
	for _, v := range []uint16{0, 4, 8} {
		if _, err := CheckFont(withFsType(t, goregular.TTF, v)); err != nil {
			t.Errorf("fsType %x abgelehnt: %v", v, err)
		}
	}
}

func TestDesignAssets(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, _ := NormalizeLetterhead(pngOf(620, 877, color.White))
	a.Name = LetterheadFirst
	if err := st.SaveDesignAsset(a); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveDesignAsset(&DesignAsset{Name: "boese", Data: []byte("x")}); err == nil {
		t.Error("unbekannter Name gespeichert")
	}
	st.SaveDesignAsset(&DesignAsset{Name: FontRegular, Data: goregular.TTF, Mime: "font/ttf", Label: "Go Regular"})
	info, err := st.DesignInfo()
	if err != nil || info.LetterFirst == nil || len(info.LetterFirst.Data) != 0 || info.LetterFirst.Size != int64(len(a.Data)) ||
		info.FontRegular == nil || info.FontRegular.Label != "Go Regular" || info.LetterFollow != nil || info.FontBold != nil {
		t.Fatalf("Info: %+v %v", info, err)
	}
	ds, err := st.DocumentSettings()
	if err != nil || ds.Design == nil || !bytes.Equal(ds.Design.LetterFirst.Data, a.Data) || !bytes.Equal(ds.Design.FontRegular.Data, goregular.TTF) {
		t.Fatal("DocumentSettings ohne Inhalt")
	}
	if s, _ := st.Settings(); s.Design != nil {
		t.Error("Settings lädt Gestaltungsdateien")
	}
	// gehört nicht in den Absender-Schnappschuss
	if err := st.SaveSettings(ds); err != nil {
		t.Fatal(err)
	}
	var raw string
	st.db.QueryRow("SELECT data FROM settings WHERE id = 1").Scan(&raw)
	if strings.Contains(raw, "letter") || strings.Contains(raw, "Design") {
		t.Errorf("Gestaltung im JSON: %s", raw)
	}
	if err := st.DeleteDesignAsset(LetterheadFirst); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DesignAssetData(LetterheadFirst); err != ErrNotFound {
		t.Errorf("nach Löschen: %v", err)
	}
}
