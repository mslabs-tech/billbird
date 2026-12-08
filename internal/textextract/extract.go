// Package textextract liest den Text aus Belegdateien für die Volltextsuche: PDF (Textebene, keine Texterkennung
// in Bildern) und XML (E-Rechnungen). Bilder liefern keinen Text. Fehlerhafte Dateien liefern "" statt eines Fehlers.
package textextract

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

// Grenzen gegen übergroße oder bösartige Dateien.
const (
	MaxPages = 100
	MaxRunes = 200000
)

// Text liefert den Text einer Datei, zu Wörtern mit einfachen Leerzeichen zusammengefasst.
func Text(name, mime string, data []byte) string {
	lower := strings.ToLower(name)
	switch {
	case mime == "application/pdf" || strings.HasSuffix(lower, ".pdf") || bytes.HasPrefix(data, []byte("%PDF-")):
		return normalize(pdfText(data))
	case strings.Contains(mime, "xml") || strings.HasSuffix(lower, ".xml"):
		return normalize(xmlText(data))
	}
	return ""
}

func pdfText(data []byte) (out string) {
	defer func() {
		if recover() != nil { // die Bibliothek bricht bei kaputten PDFs mit panic ab
			out = ""
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}
	var b strings.Builder
	n := r.NumPage()
	if n > MaxPages {
		n = MaxPages
	}
	for i := 1; i <= n && b.Len() < MaxRunes*4; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		// Zeichen in Leserichtung; neue Zeile bei anderem Y, Leerzeichen bei sichtbarer Lücke
		var lastY, lastEnd float64
		first := true
		for _, t := range p.Content().Text {
			if !first {
				switch {
				case math.Abs(t.Y-lastY) > t.FontSize*0.5:
					b.WriteByte('\n')
				case t.X-lastEnd > t.FontSize*0.15:
					b.WriteByte(' ')
				}
			}
			b.WriteString(t.S)
			lastY, lastEnd, first = t.Y, t.X+t.W, false
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func xmlText(data []byte) string {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	var b strings.Builder
	for b.Len() < MaxRunes*4 {
		tok, err := d.Token()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return b.String()
			}
			break
		}
		if cd, ok := tok.(xml.CharData); ok {
			b.Write(cd)
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// normalize fasst Leerraum zusammen, entfernt Steuerzeichen und kürzt auf MaxRunes.
func normalize(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, " ")
	}
	var b strings.Builder
	space, n := true, 0
	for _, r := range s {
		if n >= MaxRunes {
			break
		}
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			if !space {
				b.WriteByte(' ')
				space = true
				n++
			}
			continue
		}
		b.WriteRune(r)
		space = false
		n++
	}
	return strings.TrimSpace(b.String())
}
