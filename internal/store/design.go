package store

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // Briefpapier darf als PNG oder JPEG hochgeladen werden

	"golang.org/x/image/font/sfnt"
)

// Gestaltung der Dokumente: Briefpapier und eigene Schriften (Tabelle design_assets). Sie gehören nicht in den
// JSON-Datensatz der Einstellungen (und damit nicht in den Absender-Schnappschuss), sondern werden nur zum
// Erzeugen von PDFs geladen (DocumentSettings, loadDesign).

// Namen der Gestaltungsdateien.
const (
	LetterheadFirst  = "letterhead_first"
	LetterheadFollow = "letterhead_follow"
	FontRegular      = "font_regular"
	FontBold         = "font_bold"
)

// DesignAsset ist eine Gestaltungsdatei: Briefpapier als JPEG (Width/Height in Pixeln) oder eine TrueType-Schrift
// (Label = Name der Schrift).
type DesignAsset struct {
	Name      string
	Data      []byte
	Mime      string
	Width     int
	Height    int
	Label     string
	Size      int64
	UpdatedAt string
}

// Design sind die Gestaltungsdateien (nil = nicht vorhanden).
type Design struct {
	LetterFirst, LetterFollow *DesignAsset
	FontRegular, FontBold     *DesignAsset
}

// Grenzen für Uploads. Die Pixelgrenze wird vor dem Dekodieren geprüft (A4 mit 300 dpi = 2480 × 3508).
const (
	MaxLetterheadBytes  = 10 << 20
	MaxLetterheadPixels = 2600 * 3700
	MinLetterheadWidth  = 600
	MaxFontBytes        = 5 << 20
)

// Zeichen, die jede Schrift für deutsche Rechnungen können muss.
const fontRequiredRunes = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyzÄÖÜäöüß€§%&@.,:;–-·×/()"

func isDesignName(n string) bool {
	return n == LetterheadFirst || n == LetterheadFollow || n == FontRegular || n == FontBold
}

// NormalizeLetterhead prüft ein Briefpapier (PNG oder JPEG, Seitenverhältnis A4 hochkant) und speichert es als
// JPEG ohne Transparenz und ohne Metadaten.
func NormalizeLetterhead(data []byte) (*DesignAsset, error) {
	if len(data) == 0 {
		return nil, invalidf("Bitte eine Bilddatei auswählen.")
	}
	if bytes.HasPrefix(data, []byte("%PDF")) {
		return nil, invalidf("PDF-Dateien gehen nicht direkt: Bitte das Briefpapier als PNG oder JPEG exportieren (A4, z. B. 2480 × 3508 Pixel = 300 dpi).")
	}
	if len(data) > MaxLetterheadBytes {
		return nil, invalidf("Das Briefpapier ist zu groß (höchstens 10 MB).")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, invalidf("Die Datei ist kein lesbares PNG- oder JPEG-Bild.")
	}
	if cfg.Width < MinLetterheadWidth {
		return nil, invalidf("Das Briefpapier ist zu klein (mindestens %d Pixel breit, empfohlen 2480 × 3508).", MinLetterheadWidth)
	}
	if cfg.Width*cfg.Height > MaxLetterheadPixels {
		return nil, invalidf("Das Briefpapier hat zu viele Pixel (höchstens etwa 2600 × 3700, empfohlen 2480 × 3508).")
	}
	if !a4Ratio(cfg.Width, cfg.Height) {
		return nil, invalidf("Das Briefpapier muss das Seitenverhältnis von A4 hochkant haben (210 × 297 mm, z. B. 2480 × 3508 Pixel); dieses hat %d × %d.", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, invalidf("Die Datei ist kein lesbares PNG- oder JPEG-Bild.")
	}
	b := img.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return &DesignAsset{Data: out.Bytes(), Mime: "image/jpeg", Width: b.Dx(), Height: b.Dy(), Size: int64(out.Len())}, nil
}

// a4Ratio: Seitenverhältnis 210:297 mit höchstens 1 % Abweichung (ganzzahlig: |w·297 − h·210| ≤ h·210/100).
func a4Ratio(w, h int) bool {
	d := int64(w)*297 - int64(h)*210
	if d < 0 {
		d = -d
	}
	return d*100 <= int64(h)*210
}

// CheckFont prüft eine hochgeladene Schrift: TrueType (keine OpenType-CFF-, Sammel- oder Web-Schrift), Einbetten
// laut Lizenzangabe erlaubt, alle für Rechnungen nötigen Zeichen vorhanden. Liefert den Namen der Schrift.
func CheckFont(data []byte) (string, error) {
	if len(data) == 0 {
		return "", invalidf("Bitte eine Schriftdatei (.ttf) auswählen.")
	}
	if len(data) > MaxFontBytes {
		return "", invalidf("Die Schrift ist zu groß (höchstens 5 MB).")
	}
	if len(data) < 12 || !(bytes.HasPrefix(data, []byte{0, 1, 0, 0}) || bytes.HasPrefix(data, []byte("true"))) {
		return "", invalidf("Nur TrueType-Schriften (.ttf) gehen; OpenType mit CFF-Umrissen (.otf), Schriftsammlungen (.ttc) und Web-Schriften (.woff) nicht.")
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		return "", invalidf("Die Schriftdatei ist nicht lesbar.")
	}
	fsType, ok := os2FsType(data)
	if !ok {
		return "", invalidf("Die Schrift enthält keine Lizenzangabe zum Einbetten (OS/2-Tabelle fehlt).")
	}
	// fsType: 0x0002 = Einbetten nicht erlaubt, 0x0200 = nur Bitmaps einbetten
	if fsType&0x000F == 0x0002 || fsType&0x0200 != 0 {
		return "", invalidf("Die Lizenz der Schrift erlaubt kein Einbetten in Dokumente – sie lässt sich für PDFs nicht verwenden.")
	}
	var buf sfnt.Buffer
	var missing []rune
	for _, r := range fontRequiredRunes {
		if i, err := f.GlyphIndex(&buf, r); err != nil || i == 0 {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return "", invalidf("Der Schrift fehlen Zeichen, die auf Rechnungen vorkommen: %s", string(missing))
	}
	name, err := f.Name(&buf, sfnt.NameIDFull)
	if err != nil || name == "" {
		name, _ = f.Name(&buf, sfnt.NameIDFamily)
	}
	if name == "" {
		name = "eigene Schrift"
	}
	return name, nil
}

// os2FsType liest das Feld fsType der OS/2-Tabelle (Einbettungsrechte).
func os2FsType(data []byte) (uint16, bool) {
	n := int(binary.BigEndian.Uint16(data[4:6]))
	for i := 0; i < n; i++ {
		e := 12 + 16*i
		if e+16 > len(data) {
			return 0, false
		}
		if string(data[e:e+4]) == "OS/2" {
			off := int(binary.BigEndian.Uint32(data[e+8 : e+12]))
			if off+10 > len(data) {
				return 0, false
			}
			return binary.BigEndian.Uint16(data[off+8 : off+10]), true
		}
	}
	return 0, false
}

// SaveDesignAsset speichert eine geprüfte Gestaltungsdatei (ersetzt eine vorhandene).
func (s *Store) SaveDesignAsset(a *DesignAsset) error {
	if !isDesignName(a.Name) {
		return invalidf("unbekannte Gestaltungsdatei")
	}
	a.UpdatedAt = nowTS()
	_, err := s.db.Exec(`INSERT INTO design_assets(name, data, mime, width, height, label, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET data = excluded.data, mime = excluded.mime, width = excluded.width,
		height = excluded.height, label = excluded.label, updated_at = excluded.updated_at`,
		a.Name, a.Data, a.Mime, a.Width, a.Height, a.Label, a.UpdatedAt)
	return err
}

// DeleteDesignAsset entfernt eine Gestaltungsdatei. Festgeschriebene Dokumente behalten ihr gespeichertes PDF.
func (s *Store) DeleteDesignAsset(name string) error {
	if !isDesignName(name) {
		return ErrNotFound
	}
	_, err := s.db.Exec("DELETE FROM design_assets WHERE name = ?", name)
	return err
}

// DesignAssetData liefert eine Gestaltungsdatei mit Inhalt.
func (s *Store) DesignAssetData(name string) (*DesignAsset, error) {
	a := &DesignAsset{Name: name}
	err := s.db.QueryRow("SELECT data, mime, width, height, label, length(data), updated_at FROM design_assets WHERE name = ?", name).
		Scan(&a.Data, &a.Mime, &a.Width, &a.Height, &a.Label, &a.Size, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// DesignInfo liefert die Gestaltungsdateien ohne Inhalt (für die Einstellungsseite).
func (s *Store) DesignInfo() (Design, error) {
	return loadDesign(s.db, false)
}

func loadDesign(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, withData bool) (Design, error) {
	var d Design
	col := "x''"
	if withData {
		col = "data"
	}
	rows, err := q.Query("SELECT name, " + col + ", mime, width, height, label, length(data), updated_at FROM design_assets")
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		a := &DesignAsset{}
		if err := rows.Scan(&a.Name, &a.Data, &a.Mime, &a.Width, &a.Height, &a.Label, &a.Size, &a.UpdatedAt); err != nil {
			return d, err
		}
		switch a.Name {
		case LetterheadFirst:
			d.LetterFirst = a
		case LetterheadFollow:
			d.LetterFollow = a
		case FontRegular:
			d.FontRegular = a
		case FontBold:
			d.FontBold = a
		}
	}
	return d, rows.Err()
}

// DocumentSettings liefert die Einstellungen samt Gestaltungsdateien – zum Erzeugen von PDFs (z. B. Vorschau).
func (s *Store) DocumentSettings() (Settings, error) {
	return loadDocumentSettings(s.db)
}

type settingsQuerier interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func loadDocumentSettings(q settingsQuerier) (Settings, error) {
	st, err := loadSettings(q)
	if err != nil {
		return st, err
	}
	d, err := loadDesign(q, true)
	if err != nil {
		return st, err
	}
	st.Design = &d
	return st, nil
}
