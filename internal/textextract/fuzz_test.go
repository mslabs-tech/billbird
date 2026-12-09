package textextract

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// FuzzText liest beliebige Dateien als Beleg (PDF, XML, Sonstiges). Gezielt fuzzen mit
//
//	go test -run=^$ -fuzz=FuzzText -fuzztime=2m ./internal/textextract/
//
// Geprüft wird: kein Absturz und kein Hängenbleiben (Go meldet Eingaben, die länger als 10 s brauchen);
// das Ergebnis ist gültiges UTF-8, höchstens MaxRunes Zeichen lang, ohne Steuerzeichen und mit einfachen
// Leerzeichen, und dieselbe Datei liefert immer denselben Text.
func FuzzText(f *testing.F) {
	pdf := samplePDF(f, "Rechnung Nr. 2026-4711", "Summe 119,00 €")
	for _, s := range []struct {
		name, mime string
		data       []byte
	}{
		{"beleg.pdf", "application/pdf", pdf},
		{"beleg.pdf", "application/pdf", pdf[:len(pdf)/2]},
		{"scan", "", pdf},
		{"kaputt.pdf", "", []byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF")},
		{"zyklus.pdf", "", []byte("%PDF-1.4\n1 0 obj << /Type /Pages /Kids [1 0 R] /Count 1 >> endobj\n2 0 obj << /Type /Catalog /Pages 1 0 R >> endobj\ntrailer << /Root 2 0 R >>\n%%EOF")},
		{"rechnung.xml", "application/xml", []byte(`<?xml version="1.0"?><a xmlns:x="urn:y"><x:Name>Hosting  Paket</x:Name><![CDATA[INV-77]]><!-- c --></a>`)},
		{"kaputt.xml", "text/xml", []byte("<a><b>text\x00\x01</b")},
		{"foto.jpg", "image/jpeg", []byte{0xff, 0xd8, 0xff}},
		{"", "", nil},
	} {
		f.Add(s.name, s.mime, s.data)
	}
	f.Fuzz(func(t *testing.T, name, mime string, data []byte) {
		got := Text(name, mime, data)
		if !utf8.ValidString(got) {
			t.Fatalf("kein gültiges UTF-8: %q", got)
		}
		if n := utf8.RuneCountInString(got); n > MaxRunes {
			t.Errorf("%d Zeichen, höchstens %d erlaubt", n, MaxRunes)
		}
		if got != strings.TrimSpace(got) || strings.Contains(got, "  ") {
			t.Errorf("Leerraum nicht zusammengefasst: %q", got)
		}
		for _, r := range got {
			if (unicode.IsSpace(r) && r != ' ') || unicode.IsControl(r) {
				t.Errorf("Steuerzeichen %U im Text: %q", r, got)
				break
			}
		}
		if again := Text(name, mime, data); again != got {
			t.Errorf("zweites Lesen liefert anderen Text: %q ≠ %q", again, got)
		}
	})
}
