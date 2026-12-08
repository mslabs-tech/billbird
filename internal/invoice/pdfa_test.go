package invoice

import (
	"bytes"
	"regexp"
	"testing"

	"billbird/internal/einvoice"
	"billbird/internal/store"
)

// Festgeschriebene Rechnung = PDF/A-3b mit factur-x.xml (ZUGFeRD/Factur-X, EN 16931); Mahnschreiben = PDF/A-3b
// ohne Anhang. Geprüft wird die Struktur; die vollständige Prüfung mit einem Validator steht in docs/rechtliches.md.
func TestRenderPDFA3(t *testing.T) {
	inv, s := sample()
	inv.FinalizedAt = "2026-12-07T10:00:00Z"
	pdf, xml, err := Render(inv, s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"%PDF-1.7\n", "<pdfaid:part>3</pdfaid:part>", "<pdfaid:conformance>B</pdfaid:conformance>",
		"<fx:ConformanceLevel>EN 16931</fx:ConformanceLevel>", "<fx:DocumentFileName>factur-x.xml</fx:DocumentFileName>",
		"/AFRelationship /Alternative", "/Subtype /text#2Fxml", "/OutputIntents", "/CreationDate (D:20261207100000+00'00')",
		"<xmp:CreateDate>2026-12-07T10:00:00+00:00</xmp:CreateDate>", "/ID ["} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Errorf("PDF ohne %q", want)
		}
	}
	// genau ein eingebettetes XML, identisch mit dem gespeicherten
	got, ok := einvoice.FromPDF(pdf)
	if !ok || !bytes.Equal(got, bytes.TrimSpace(xml)) {
		t.Error("eingebettetes XML weicht ab")
	}
	if n := bytes.Count(pdf, []byte("/Type /EmbeddedFile")); n != 1 {
		t.Errorf("%d eingebettete Dateien", n)
	}
	// Das Profil im XMP muss zum Profil im XML passen
	if !bytes.Contains(xml, []byte("urn:cen.eu:en16931:2017")) {
		t.Error("XML nicht im Profil EN 16931")
	}
	// alle Schriften eingebettet (PDF/A verlangt das)
	desc := regexp.MustCompile(`/Type /FontDescriptor[^>]*>>`).FindAll(pdf, -1)
	if len(desc) == 0 {
		t.Fatal("keine Schriften")
	}
	for _, d := range desc {
		if !bytes.Contains(d, []byte("/FontFile2 ")) {
			t.Errorf("Schrift nicht eingebettet: %s", d)
		}
	}
	if bytes.Contains(pdf, []byte("/BaseFont /Helvetica")) || bytes.Contains(pdf, []byte("/Subtype /Type1")) {
		t.Error("nicht eingebettete Standardschrift")
	}

	d := &store.Dunning{Level: 1, IssueDate: "2026-12-28", DueDate: "2027-01-04", OpenCents: inv.GrossCents, Text: "Bitte zahlen.", CreatedAt: "2026-12-28T09:00:00Z"}
	dp, err := RenderDunning(d, inv, s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(dp, []byte("<pdfaid:part>3</pdfaid:part>")) || bytes.Contains(dp, []byte("factur-x")) || bytes.Contains(dp, []byte("/EmbeddedFile")) {
		t.Error("Mahnschreiben kein PDF/A-3 ohne Anhang")
	}
}
