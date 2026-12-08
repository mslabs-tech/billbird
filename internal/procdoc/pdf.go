package procdoc

import (
	"bytes"
	"fmt"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// PDF setzt eine gespeicherte Version als PDF. Grundlage ist ausschließlich der
// gespeicherte Text – so bleibt jede Version genau so, wie sie gespeichert wurde.
func PDF(doc, footer string) ([]byte, error) {
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("Sans", "", goregular.TTF)
	p.AddUTF8FontFromBytes("Sans", "B", gobold.TTF)
	p.SetMargins(20, 18, 20)
	p.SetAutoPageBreak(true, 20)
	p.AliasNbPages("{nb}")
	p.SetTitle("Verfahrensdokumentation", true)
	p.SetCreator("Billbird", true)
	p.SetFooterFunc(func() {
		p.SetY(-12)
		p.SetFont("Sans", "", 7.5)
		p.SetTextColor(110, 110, 110)
		p.CellFormat(0, 4, fmt.Sprintf("%s · Seite %d von {nb}", footer, p.PageNo()), "", 0, "R", false, 0, "")
		p.SetTextColor(0, 0, 0)
	})
	p.AddPage()
	const w = 170.0
	for _, b := range Blocks(doc) {
		switch b.Kind {
		case "h1":
			p.SetFont("Sans", "B", 16)
			p.MultiCell(w, 7, b.Text, "", "L", false)
			p.Ln(2)
		case "h2":
			p.Ln(3)
			p.SetFont("Sans", "B", 12.5)
			p.MultiCell(w, 6, b.Text, "", "L", false)
			p.Ln(1)
		case "h3":
			p.Ln(1)
			p.SetFont("Sans", "B", 10.5)
			p.MultiCell(w, 5, b.Text, "", "L", false)
		case "li":
			p.SetFont("Sans", "", 10)
			x := p.GetX()
			p.CellFormat(5, 5, "•", "", 0, "L", false, 0, "")
			p.MultiCell(w-5, 5, b.Text, "", "L", false)
			p.SetX(x)
		default:
			p.SetFont("Sans", "", 10)
			p.MultiCell(w, 5, b.Text, "", "L", false)
			p.Ln(2)
		}
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
