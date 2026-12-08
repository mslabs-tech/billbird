package textextract

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/goregular"
)

func samplePDF(t *testing.T, lines ...string) []byte {
	t.Helper()
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("Sans", "", goregular.TTF)
	p.SetFont("Sans", "", 11)
	for i, l := range lines {
		if i > 0 && i%40 == 0 {
			p.AddPage()
		}
		if i == 0 {
			p.AddPage()
		}
		p.CellFormat(180, 6, l, "", 1, "L", false, 0, "")
	}
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPDF(t *testing.T) {
	data := samplePDF(t, "Rechnung Nr. 2026-4711", "Büromaterial: Druckerpapier A4", "Summe 119,00 €")
	got := Text("beleg.pdf", "application/pdf", data)
	for _, want := range []string{"2026-4711", "Büromaterial", "Druckerpapier", "119,00"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q fehlt in %q", want, got)
		}
	}
	if strings.Contains(got, "  ") || strings.Contains(got, "\n") {
		t.Errorf("Leerraum nicht zusammengefasst: %q", got)
	}
}

func TestXML(t *testing.T) {
	x := `<?xml version="1.0"?><rsm:CrossIndustryInvoice xmlns:rsm="urn:x"><ram:Name xmlns:ram="urn:y">Hosting
	Paket   Pro</ram:Name><ram:ID xmlns:ram="urn:y">INV-77</ram:ID></rsm:CrossIndustryInvoice>`
	if got := Text("rechnung.xml", "application/xml", []byte(x)); got != "Hosting Paket Pro INV-77" {
		t.Errorf("XML: %q", got)
	}
}

func TestBrokenAndOther(t *testing.T) {
	for name, data := range map[string][]byte{
		"kaputt.pdf": []byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF"),
		"leer.pdf":   nil,
		"halb.pdf":   samplePDF(t, "abc")[:200],
		"foto.jpg":   []byte{0xff, 0xd8, 0xff},
		"kaputt.xml": []byte("<a><b>text"),
	} {
		got := Text(name, "", data) // darf nicht abbrechen
		if name == "kaputt.xml" && got != "text" {
			t.Errorf("%s: %q", name, got)
		}
		if name == "foto.jpg" && got != "" {
			t.Errorf("Bild liefert Text: %q", got)
		}
	}
}

func TestLimits(t *testing.T) {
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = strings.Repeat("Wort ", 30)
	}
	got := Text("lang.pdf", "application/pdf", samplePDF(t, lines...))
	if n := len([]rune(got)); n == 0 || n > MaxRunes {
		t.Errorf("Länge %d", n)
	}
	if got := normalize(strings.Repeat("x", MaxRunes+10)); len(got) != MaxRunes {
		t.Errorf("gekürzt auf %d", len(got))
	}
}
