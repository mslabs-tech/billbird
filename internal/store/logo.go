package store

import (
	"bytes"
	"database/sql"
	"errors"
	"image"
	"image/draw"
	_ "image/gif" // Formate, die als Logo hochgeladen werden dürfen
	_ "image/jpeg"
	"image/png"
)

// Logo ist das Firmenlogo für den Briefkopf. PNG enthält ein normalisiertes PNG (8 Bit je Kanal,
// nicht interlaced, RGB oder RGBA), das sich ohne Umwege in PDFs einbetten lässt.
type Logo struct {
	PNG           []byte
	Width, Height int
	UpdatedAt     string
}

// Grenzen für hochgeladene Logos. Die Pixelgrenze wird vor dem Dekodieren geprüft, damit ein
// präpariertes Bild mit riesigen Abmessungen keinen Speicher verbraucht.
const (
	MaxLogoBytes  = 2 << 20
	MaxLogoPixels = 4000 * 4000
	MinLogoSide   = 16
)

func loadLogo(q interface {
	QueryRow(string, ...any) *sql.Row
}) (*Logo, error) {
	l := &Logo{}
	err := q.QueryRow("SELECT png, width, height, updated_at FROM logo WHERE id = 1").Scan(&l.PNG, &l.Width, &l.Height, &l.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return l, nil
}

// NormalizeLogo prüft ein hochgeladenes Bild (PNG, JPEG oder GIF) und wandelt es in ein einfaches PNG um.
// Metadaten (z. B. EXIF mit Standort) fallen dabei weg.
func NormalizeLogo(data []byte) (*Logo, error) {
	if len(data) == 0 {
		return nil, invalidf("Bitte eine Bilddatei auswählen.")
	}
	if len(data) > MaxLogoBytes {
		return nil, invalidf("Das Logo ist zu groß (höchstens 2 MB).")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, invalidf("Die Datei ist kein lesbares PNG-, JPEG- oder GIF-Bild.")
	}
	if cfg.Width < MinLogoSide || cfg.Height < MinLogoSide {
		return nil, invalidf("Das Logo ist zu klein (mindestens %d × %d Pixel).", MinLogoSide, MinLogoSide)
	}
	if cfg.Width*cfg.Height > MaxLogoPixels {
		return nil, invalidf("Das Logo hat zu viele Pixel (höchstens 4000 × 4000).")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, invalidf("Die Datei ist kein lesbares PNG-, JPEG- oder GIF-Bild.")
	}
	b := img.Bounds()
	rgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	var out bytes.Buffer
	// ohne Transparenz schreibt png.Encode RGB, sonst RGBA
	if err := png.Encode(&out, rgba); err != nil {
		return nil, err
	}
	return &Logo{PNG: out.Bytes(), Width: b.Dx(), Height: b.Dy()}, nil
}

// SaveLogo prüft, normalisiert und speichert das Logo (ersetzt ein vorhandenes).
func (s *Store) SaveLogo(data []byte) (*Logo, error) {
	l, err := NormalizeLogo(data)
	if err != nil {
		return nil, err
	}
	l.UpdatedAt = nowTS()
	_, err = s.db.Exec(`INSERT INTO logo(id, png, width, height, updated_at) VALUES(1, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET png = excluded.png, width = excluded.width, height = excluded.height, updated_at = excluded.updated_at`,
		l.PNG, l.Width, l.Height, l.UpdatedAt)
	return l, err
}

// DeleteLogo entfernt das Logo. Festgeschriebene Dokumente behalten es, ihr PDF ist gespeichert.
func (s *Store) DeleteLogo() error {
	_, err := s.db.Exec("DELETE FROM logo WHERE id = 1")
	return err
}
