package store

import (
	"bytes"
	"context"
	"testing"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/goregular"
)

func pdfWith(t *testing.T, text string) []byte {
	t.Helper()
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("Sans", "", goregular.TTF)
	p.SetFont("Sans", "", 11)
	p.AddPage()
	p.MultiCell(180, 6, text, "", "L", false)
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFTSQuery(t *testing.T) {
	for in, want := range map[string]string{
		"Büro":                 `"Büro"*`,
		"  hosting  paket ":    `"hosting"* "paket"*`,
		`"x OR y" NEAR(a b) *`: `"x"* "OR"* "y"* "NEAR"* "a"* "b"*`,
		"RE-2026/0042":         `"RE"* "2026"* "0042"*`,
		"%_-":                  "",
	} {
		if got := ftsQuery(in); got != want {
			t.Errorf("ftsQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFulltextReceipts(t *testing.T) {
	st := openTest(t)
	find := func(q string) []int64 {
		t.Helper()
		list, err := st.Receipts(ReceiptFilter{Q: q, Limit: -1})
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		var ids []int64
		for _, r := range list {
			ids = append(ids, r.ID)
		}
		return ids
	}
	a := &Receipt{Kind: "expense", Date: "2026-11-02", Supplier: "Bürobedarf Schmidt", Category: "sonstige", GrossCents: 11900, NetCents: 10000, TaxCents: 1900}
	b := &Receipt{Kind: "expense", Date: "2026-11-03", Supplier: "Hosting AG", Category: "sonstige", GrossCents: 595, NetCents: 500, TaxCents: 95}
	st.SaveReceipt(a)
	st.SaveReceipt(b)
	if err := st.AddReceiptFile(a.ID, "scan.pdf", "application/pdf", pdfWith(t, "Lieferschein 88123\nDruckerpatronen schwarz, Kopierpapier")); err != nil {
		t.Fatal(err)
	}
	st.AddReceiptFile(b.ID, "rechnung.xml", "application/xml", []byte(`<Invoice><Note>Serverpaket Größe L</Note></Invoice>`))
	for q, want := range map[string]int{
		"kopierpapier":            1, // im PDF-Text
		"druckerpat":              1, // Wortanfang
		"Druckerpatronen 88123":   1, // alle Wörter
		"Druckerpatronen Hosting": 0,
		"grosse":                  0, // ß ≠ ss (unicode61 faltet nur Akzente)
		"große":                   1, // im XML
		"buro":                    1, // Umlaut ohne Punkte
		"serverpaket":             1,
		"5,95":                    1, // Betrag wie bisher
		`") OR ("`:                0,
	} {
		if got := find(q); len(got) != want {
			t.Errorf("%q: %v", q, got)
		}
	}
	if snip := st.ReceiptSnippet(a.ID, "kopierpapier"); snip == "" || !bytes.Contains([]byte(snip), []byte("»Kopierpapier«")) {
		t.Errorf("Fundstelle: %q", snip)
	}
	// Änderungen am Beleg und an den Dateien halten den Index aktuell
	a.Description = "Quartalsbestellung"
	if err := st.SaveReceipt(a); err != nil {
		t.Fatal(err)
	}
	if len(find("quartalsbest")) != 1 {
		t.Error("Beschreibung nicht im Index")
	}
	var fileID int64
	st.db.QueryRow("SELECT id FROM receipt_files WHERE receipt_id = ?", a.ID).Scan(&fileID)
	if err := st.DeleteReceiptFile(fileID); err != nil {
		t.Fatal(err)
	}
	if len(find("kopierpapier")) != 0 {
		t.Error("gelöschte Datei noch im Index")
	}
	st.DeleteReceipt(b.ID)
	var n int
	st.db.QueryRow("SELECT COUNT(*) FROM receipt_fts").Scan(&n)
	if n != 1 {
		t.Errorf("%d Indexeinträge nach Löschen", n)
	}
	// Nachholen (z. B. nach Update): Text fehlt → wird gelesen
	st.AddReceiptFile(a.ID, "nachtrag.pdf", "application/pdf", pdfWith(t, "Nachlieferung Toner"))
	st.db.Exec("UPDATE receipt_files SET text = NULL")
	if len(find("toner")) != 0 {
		t.Fatal("Text trotz NULL im Index")
	}
	if got, err := st.IndexPendingFiles(context.Background()); err != nil || got != 1 {
		t.Fatalf("nachholen: %d %v", got, err)
	}
	if len(find("toner")) != 1 {
		t.Error("nachgeholter Text fehlt")
	}
	if got, _ := st.IndexPendingFiles(context.Background()); got != 0 {
		t.Error("zweimal gelesen")
	}
}
