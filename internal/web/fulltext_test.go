package web

import (
	"bytes"
	"net/url"
	"strings"
	"testing"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/goregular"
)

// Volltextsuche: Text aus einem hochgeladenen PDF findet den Beleg in der Belegliste und in der Schnellsuche.
func TestFlowFulltext(t *testing.T) {
	_, c := setup(t)
	login(t, c)
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("Sans", "", goregular.TTF)
	p.SetFont("Sans", "", 11)
	p.AddPage()
	p.MultiCell(180, 6, "Wartungsvertrag Heizungsanlage\nObjekt Gartenweg 7", "", "L", false)
	var pdf bytes.Buffer
	if err := p.Output(&pdf); err != nil {
		t.Fatal(err)
	}
	code, body, _ := c.multipart("/receipts", url.Values{"kind": {"expense"}, "supplier": {"Haustechnik"}, "date": {"2026-12-01"},
		"category": {"sonstige"}, "gross": {"119,00"}, "tax": {"19,00"}}, map[string][]byte{"vertrag.pdf": pdf.Bytes()})
	if code != 200 {
		t.Fatalf("Beleg: %d %s", code, flashOf(body))
	}
	_, body = c.get("/receipts?jahr=2026&q=heizungs")
	if !strings.Contains(body, "Haustechnik") || !strings.Contains(body, "»Heizungsanlage«") {
		t.Error("Belegliste findet PDF-Text nicht")
	}
	_, body = c.get("/search?q=gartenweg")
	if !strings.Contains(body, "Haustechnik") || !strings.Contains(body, "»Gartenweg«") {
		t.Error("Schnellsuche findet PDF-Text nicht")
	}
	if _, body = c.get("/receipts?jahr=2026&q=Wasserschaden"); strings.Contains(body, "Haustechnik") {
		t.Error("falscher Treffer")
	}
}
