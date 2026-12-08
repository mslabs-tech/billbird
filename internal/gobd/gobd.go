// Package gobd erzeugt den Datenexport für die Betriebsprüfung (Datenträgerüberlassung, GoBD Rz. 165 ff.):
// ein ZIP mit CSV-Tabellen, der Beschreibung index.xml nach dem Beschreibungsstandard für die
// Datenträgerüberlassung und der zugehörigen DTD (gdpdu-01-09-2004.dtd), die im selben Verzeichnis wie
// index.xml liegen muss.
//
// Format der Tabellen (in index.xml so beschrieben): UTF-8 ohne BOM, Semikolon als Spaltentrenner, CRLF als
// Satzende, Text in doppelten Anführungszeichen (innere verdoppelt), Zeilenumbrüche im Text nur als LF, Dezimalkomma
// ohne Tausendertrenner, Minuszeichen vorangestellt, Datum TT.MM.JJJJ. Die erste Zeile enthält die Spaltennamen und
// wird über <Range><From>2</From></Range> übersprungen.
package gobd

import (
	"archive/zip"
	_ "embed"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"
)

// DTDName ist der Dateiname der DTD im Export (so in index.xml referenziert).
const DTDName = "gdpdu-01-09-2004.dtd"

//go:embed gdpdu-01-09-2004.dtd
var dtd []byte

// Kind ist der Datentyp einer Spalte.
type Kind int

const (
	AlphaNumeric Kind = iota
	Numeric
	Date
)

// Column beschreibt eine Spalte. Accuracy gilt für Numeric (Nachkommastellen).
type Column struct {
	Name        string
	Description string
	Kind        Kind
	Accuracy    int
}

// ForeignKey verweist von der Spalte Column auf den Primärschlüssel gleichen Namens der Tabelle References (Name).
type ForeignKey struct {
	Column     string
	References string
}

// Table ist eine Tabelle des Exports. Die erste Spalte ist der Primärschlüssel, wenn Key gesetzt ist.
type Table struct {
	File        string // Dateiname im ZIP, z. B. rechnungen.csv
	Name        string // logischer Name (für Verweise)
	Description string
	Key         bool
	Columns     []Column
	ForeignKeys []ForeignKey
	Rows        [][]string // bereits formatierte Werte (siehe Cents, Qty, Day)
}

// DataSet ist der ganze Export.
type DataSet struct {
	Supplier, Location, Comment string
	From, To                    string // Zeitraum (JJJJ-MM-TT) für <Validity>
	Tables                      []Table
}

// Cents formatiert einen Betrag in Cent als Dezimalzahl mit Komma („-1234,50“).
func Cents(v int64) string { return Fixed(v, 2) }

// Fixed formatiert eine Ganzzahl mit dec Nachkommastellen (Menge in Tausendsteln: Fixed(q, 3)).
func Fixed(v int64, dec int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	p := int64(1)
	for range dec {
		p *= 10
	}
	s := fmt.Sprintf("%d", v/p)
	if dec > 0 {
		s += fmt.Sprintf(",%0*d", dec, v%p)
	}
	if neg {
		s = "-" + s
	}
	return s
}

// Day wandelt JJJJ-MM-TT (auch mit Uhrzeit dahinter) in TT.MM.JJJJ; leer bleibt leer.
func Day(iso string) string {
	if len(iso) < 10 {
		return ""
	}
	t, err := time.Parse("2006-01-02", iso[:10])
	if err != nil {
		return ""
	}
	return t.Format("02.01.2006")
}

// Validate prüft die Tabellen (Spaltenzahl je Zeile, Verweise auf vorhandene Tabellen, eindeutige Namen).
func (ds *DataSet) Validate() error {
	names, files := map[string]*Table{}, map[string]bool{}
	for i := range ds.Tables {
		t := &ds.Tables[i]
		if t.Name == "" || t.File == "" || len(t.Columns) == 0 {
			return fmt.Errorf("Tabelle %q unvollständig beschrieben", t.Name)
		}
		if names[t.Name] != nil || files[t.File] {
			return fmt.Errorf("Tabelle %q doppelt", t.Name)
		}
		names[t.Name], files[t.File] = t, true
		for r, row := range t.Rows {
			if len(row) != len(t.Columns) {
				return fmt.Errorf("Tabelle %s, Zeile %d: %d statt %d Werte", t.Name, r+1, len(row), len(t.Columns))
			}
		}
	}
	for _, t := range ds.Tables {
		for _, fk := range t.ForeignKeys {
			ref := names[fk.References]
			if ref == nil || !ref.Key || ref.Columns[0].Name != fk.Column {
				return fmt.Errorf("Tabelle %s: Verweis %s → %s passt zu keinem Primärschlüssel", t.Name, fk.Column, fk.References)
			}
			col := -1
			for k, c := range t.Columns {
				if c.Name == fk.Column {
					col = k
				}
			}
			if col < 0 || t.Columns[col].Kind != ref.Columns[0].Kind {
				return fmt.Errorf("Tabelle %s: Spalte %s fehlt oder hat einen anderen Typ als der Schlüssel", t.Name, fk.Column)
			}
			// jeder Verweis muss auf eine gelieferte Zeile zeigen (sonst ist der Export nicht schlüssig)
			keys := map[string]bool{}
			for _, row := range ref.Rows {
				keys[row[0]] = true
			}
			for r, row := range t.Rows {
				if v := row[col]; v != "" && !keys[v] {
					return fmt.Errorf("Tabelle %s, Zeile %d: %s %s fehlt in %s", t.Name, r+1, fk.Column, v, fk.References)
				}
			}
		}
	}
	return nil
}

// Write schreibt den Export als ZIP: index.xml, DTD und je Tabelle eine CSV-Datei.
func (ds *DataSet) Write(w io.Writer) error {
	if err := ds.Validate(); err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	now := time.Now()
	add := func(name string, data []byte) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	idx, err := ds.IndexXML()
	if err != nil {
		return err
	}
	if err := add("index.xml", idx); err != nil {
		return err
	}
	if err := add(DTDName, dtd); err != nil {
		return err
	}
	for _, t := range ds.Tables {
		if err := add(t.File, t.CSV()); err != nil {
			return err
		}
	}
	return zw.Close()
}

// CSV liefert die Tabelle mit Kopfzeile im beschriebenen Format.
func (t *Table) CSV() []byte {
	var b strings.Builder
	line := func(vals []string, kinds func(int) Kind) {
		for i, v := range vals {
			if i > 0 {
				b.WriteByte(';')
			}
			if kinds(i) == AlphaNumeric {
				v = strings.ReplaceAll(v, "\r\n", "\n")
				v = strings.ReplaceAll(v, "\r", "\n")
				b.WriteString(`"` + strings.ReplaceAll(v, `"`, `""`) + `"`)
			} else {
				b.WriteString(v)
			}
		}
		b.WriteString("\r\n")
	}
	head := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		head[i] = c.Name
	}
	line(head, func(int) Kind { return AlphaNumeric })
	for _, row := range t.Rows {
		line(row, func(i int) Kind { return t.Columns[i].Kind })
	}
	return []byte(b.String())
}

// IndexXML erzeugt die Beschreibung nach dem Beschreibungsstandard (Reihenfolge der Elemente wie in der DTD).
func (ds *DataSet) IndexXML() ([]byte, error) {
	var b strings.Builder
	esc := func(s string) string {
		var e strings.Builder
		xml.EscapeText(&e, []byte(s))
		return e.String()
	}
	el := func(indent int, name, val string) {
		fmt.Fprintf(&b, "%s<%s>%s</%s>\n", strings.Repeat("  ", indent), name, esc(val), name)
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE DataSet SYSTEM "` + DTDName + `">` + "\n")
	b.WriteString("<DataSet>\n")
	el(1, "Version", "1.0")
	b.WriteString("  <DataSupplier>\n")
	el(2, "Name", ds.Supplier)
	el(2, "Location", ds.Location)
	el(2, "Comment", ds.Comment)
	b.WriteString("  </DataSupplier>\n  <Media>\n")
	el(2, "Name", "Datenpaket 1")
	for _, t := range ds.Tables {
		b.WriteString("    <Table>\n")
		el(3, "URL", t.File)
		el(3, "Name", t.Name)
		if t.Description != "" {
			el(3, "Description", t.Description)
		}
		if ds.From != "" && ds.To != "" {
			b.WriteString("      <Validity>\n        <Range>\n")
			el(5, "From", Day(ds.From))
			el(5, "To", Day(ds.To))
			b.WriteString("        </Range>\n")
			el(4, "Format", "DD.MM.YYYY")
			b.WriteString("      </Validity>\n")
		}
		b.WriteString("      <UTF8/>\n")
		el(3, "DecimalSymbol", ",")
		el(3, "DigitGroupingSymbol", ".")
		b.WriteString("      <Range>\n")
		el(4, "From", "2")
		b.WriteString("      </Range>\n      <VariableLength>\n")
		el(4, "ColumnDelimiter", ";")
		b.WriteString("        <RecordDelimiter>&#13;&#10;</RecordDelimiter>\n")
		el(4, "TextEncapsulator", `"`)
		for i, c := range t.Columns {
			tag := "VariableColumn"
			if i == 0 && t.Key {
				tag = "VariablePrimaryKey"
			}
			fmt.Fprintf(&b, "        <%s>\n", tag)
			el(5, "Name", c.Name)
			if c.Description != "" {
				el(5, "Description", c.Description)
			}
			switch c.Kind {
			case Numeric:
				fmt.Fprintf(&b, "          <Numeric>\n            <Accuracy>%d</Accuracy>\n          </Numeric>\n", c.Accuracy)
			case Date:
				b.WriteString("          <Date>\n            <Format>DD.MM.YYYY</Format>\n          </Date>\n")
			default:
				b.WriteString("          <AlphaNumeric/>\n")
			}
			fmt.Fprintf(&b, "        </%s>\n", tag)
		}
		for _, fk := range t.ForeignKeys {
			b.WriteString("        <ForeignKey>\n")
			el(5, "Name", fk.Column)
			el(5, "References", fk.References)
			b.WriteString("        </ForeignKey>\n")
		}
		b.WriteString("      </VariableLength>\n    </Table>\n")
	}
	b.WriteString("  </Media>\n</DataSet>\n")
	return []byte(b.String()), nil
}
