package gobd

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sample() *DataSet {
	return &DataSet{Supplier: "Muster & Söhne GmbH", Location: "Musterstadt", Comment: "Test <1>", From: "2026-01-01", To: "2026-12-31",
		Tables: []Table{
			{File: "rechnungen.csv", Name: "Rechnungen", Description: "Ausgangsrechnungen", Key: true,
				Columns: []Column{{Name: "Rechnungs-ID", Kind: Numeric}, {Name: "Nummer"}, {Name: "Datum", Kind: Date}, {Name: "Brutto", Kind: Numeric, Accuracy: 2}},
				Rows:    [][]string{{"1", "RE-2026-0001", Day("2026-12-08"), Cents(11900)}, {"2", `Text "mit" ; Zeichen` + "\r\nZeile 2", Day(""), Cents(-5)}}},
			{File: "positionen.csv", Name: "Rechnungspositionen",
				Columns:     []Column{{Name: "Rechnungs-ID", Kind: Numeric}, {Name: "Menge", Kind: Numeric, Accuracy: 3}},
				ForeignKeys: []ForeignKey{{"Rechnungs-ID", "Rechnungen"}},
				Rows:        [][]string{{"1", Fixed(1500, 3)}, {"2", Fixed(-250, 3)}}},
		}}
}

func TestFormat(t *testing.T) {
	for in, want := range map[int64]string{0: "0,00", 5: "0,05", -5: "-0,05", 123456: "1234,56", -100: "-1,00"} {
		if got := Cents(in); got != want {
			t.Errorf("Cents(%d) = %s, erwartet %s", in, got, want)
		}
	}
	if Fixed(1500, 3) != "1,500" || Fixed(7, 0) != "7" || Day("2026-02-28T10:00:00Z") != "28.02.2026" || Day("x") != "" {
		t.Error("Fixed/Day")
	}
}

func TestCSV(t *testing.T) {
	ds := sample()
	got := string(ds.Tables[0].CSV())
	want := "\"Rechnungs-ID\";\"Nummer\";\"Datum\";\"Brutto\"\r\n1;\"RE-2026-0001\";08.12.2026;119,00\r\n2;\"Text \"\"mit\"\" ; Zeichen\nZeile 2\";;-0,05\r\n"
	if got != want {
		t.Errorf("CSV:\n%q\nerwartet\n%q", got, want)
	}
}

func TestValidate(t *testing.T) {
	ds := sample()
	if err := ds.Validate(); err != nil {
		t.Fatal(err)
	}
	ds.Tables[1].Rows = append(ds.Tables[1].Rows, []string{"3", "1,000"})
	if err := ds.Validate(); err == nil || !strings.Contains(err.Error(), "fehlt in Rechnungen") {
		t.Errorf("verwaister Verweis: %v", err)
	}
	ds = sample()
	ds.Tables[1].Rows[0] = []string{"1"}
	if err := ds.Validate(); err == nil {
		t.Error("falsche Spaltenzahl")
	}
	ds = sample()
	ds.Tables[1].ForeignKeys[0].References = "Fehlt"
	if err := ds.Validate(); err == nil {
		t.Error("Verweis auf fehlende Tabelle")
	}
}

// Das ZIP enthält index.xml, DTD und Tabellen; index.xml ist gültig nach der DTD (xmllint, falls vorhanden).
func TestWriteValidXML(t *testing.T) {
	var buf bytes.Buffer
	if err := sample().Write(&buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		os.WriteFile(filepath.Join(dir, f.Name), b, 0o600)
	}
	if strings.Join(names, ",") != "index.xml,"+DTDName+",rechnungen.csv,positionen.csv" {
		t.Errorf("Dateien: %v", names)
	}
	idx, _ := os.ReadFile(filepath.Join(dir, "index.xml"))
	for _, want := range []string{`<!DOCTYPE DataSet SYSTEM "gdpdu-01-09-2004.dtd">`, "<Name>Muster &amp; Söhne GmbH</Name>", "<Comment>Test &lt;1&gt;</Comment>",
		"<VariablePrimaryKey>\n          <Name>Rechnungs-ID</Name>", "<References>Rechnungen</References>", "<Accuracy>3</Accuracy>",
		"<From>01.01.2026</From>", "<RecordDelimiter>&#13;&#10;</RecordDelimiter>"} {
		if !bytes.Contains(idx, []byte(want)) {
			t.Errorf("index.xml ohne %q", want)
		}
	}
	lint, err := exec.LookPath("xmllint")
	if err != nil {
		t.Skip("xmllint nicht vorhanden – DTD-Prüfung übersprungen")
	}
	// Die offizielle DTD hat ein mehrdeutiges Inhaltsmodell für Media (Command*, Table*, Command*), das libxml2
	// unabhängig vom Dokument bemängelt. Geprüft wird deshalb gegen eine Kopie, in der nur dieses Modell
	// eindeutig ist (ohne Commands, die Billbird nicht verwendet); ausgeliefert wird die DTD unverändert.
	const media = "<!ELEMENT Media (Name, Command*, Table*, Command*, AcceptNoTables?)>"
	if !bytes.Contains(dtd, []byte(media)) {
		t.Fatal("DTD verändert")
	}
	strict := bytes.Replace(dtd, []byte(media), []byte("<!ELEMENT Media (Name, Table*, AcceptNoTables?)>"), 1)
	os.WriteFile(filepath.Join(dir, "strict.dtd"), strict, 0o600)
	out, err := exec.Command(lint, "--noout", "--dtdvalid", filepath.Join(dir, "strict.dtd"), filepath.Join(dir, "index.xml")).CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Errorf("index.xml nicht gültig nach der DTD: %v\n%s", err, out)
	}
	// Gegenprobe: ein Fehler in der Reihenfolge wird erkannt
	bad := bytes.Replace(idx, []byte("<UTF8/>"), []byte("<UTF8/>\n<Name>x</Name>"), 1)
	os.WriteFile(filepath.Join(dir, "bad.xml"), bad, 0o600)
	if out, err := exec.Command(lint, "--noout", "--dtdvalid", filepath.Join(dir, "strict.dtd"), filepath.Join(dir, "bad.xml")).CombinedOutput(); err == nil {
		t.Errorf("ungültige Reihenfolge nicht erkannt: %s", out)
	}
}
