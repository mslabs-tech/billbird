package invoice

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"

	"billbird/internal/store"
)

// Seitenränder aller Schreiben (mm).
const left, right, width = 20.0, 15.0, 175.0

type kv struct{ k, v string }

// letter ist ein Geschäftsbrief nach DIN 5008 (Form B, Fensterumschlag): Briefkopf, Anschriftfeld,
// Infoblock rechts und Fußzeile mit den Firmenangaben. Rechnungen und Mahnungen nutzen ihn gleich.
type letter struct {
	p           *fpdf.Fpdf
	tr          func(string) string // gibt den Text zurück und meldet ihn an sink (Tests)
	gray, black func()
}

// recipient ist das Anschriftfeld der Rechnung.
func recipient(inv *store.Invoice) []string {
	addr := []string{inv.CustName, inv.CustContact, inv.CustStreet, strings.TrimSpace(inv.CustZip + " " + inv.CustCity)}
	if c := strings.ToUpper(inv.CustCountry); c != "" && c != "DE" {
		addr = append(addr, countryName(c))
	}
	return addr
}

func newLetter(s store.Settings, title, number string, addr []string, info []kv, draft bool, sink func(string)) *letter {
	p := fpdf.New("P", "mm", "A4", "")
	// Eingebettete Schrift (sieht überall gleich aus und ist Voraussetzung für PDF/A)
	regular, bold := Fonts(s)
	p.AddUTF8FontFromBytes("Sans", "", regular)
	p.AddUTF8FontFromBytes("Sans", "B", bold)
	p.AddUTF8FontFromBytes("Sans", "U", regular)
	// Briefpapier: ganze Seite als Hintergrund, eigenes für die Folgeseiten (ohne = leer)
	var bgFirst, bgFollow bool
	if d := s.Design; d != nil {
		opt := fpdf.ImageOptions{ImageType: "JPG"}
		if d.LetterFirst != nil && len(d.LetterFirst.Data) > 0 {
			p.RegisterImageOptionsReader("letterhead1", opt, bytes.NewReader(d.LetterFirst.Data))
			bgFirst = true
		}
		if d.LetterFollow != nil && len(d.LetterFollow.Data) > 0 {
			p.RegisterImageOptionsReader("letterhead2", opt, bytes.NewReader(d.LetterFollow.Data))
			bgFollow = true
		}
	}
	l := &letter{p: p,
		tr: func(s string) string {
			if sink != nil {
				sink(s)
			}
			return s
		},
		gray:  func() { p.SetTextColor(110, 110, 110) },
		black: func() { p.SetTextColor(20, 20, 20) },
	}
	tr, gray, black := l.tr, l.gray, l.black
	p.SetMargins(left, 15, right)
	p.SetAutoPageBreak(true, 35)
	p.AliasNbPages("{nb}")
	p.SetTitle(title+" "+number, true)
	p.SetAuthor(s.CompanyName, true)
	p.SetCreator("Billbird", true)

	p.SetFooterFunc(func() {
		if s.HideFooter {
			// Pflichtangaben (§ 14 Abs. 4 Nr. 2 UStG, Registerangaben) bleiben als eine Zeile stehen
			if legal := joinNonEmpty([]string{nonEmpty("Steuernr. ", s.TaxNumber), nonEmpty("USt-IdNr. ", s.VatID), s.Register}, " · "); legal != "" {
				p.SetXY(left, -14)
				p.SetFont("Sans", "", 7)
				gray()
				p.CellFormat(width, 4, tr(legal), "", 0, "L", false, 0, "")
			}
			p.SetXY(left, -10)
			p.SetFont("Sans", "", 7)
			gray()
			p.CellFormat(width, 4, tr(fmt.Sprintf("%s %s · Seite %d von {nb}", title, number, p.PageNo())), "", 0, "R", false, 0, "")
			black()
			return
		}
		bank := []string{s.BankName, nonEmpty("IBAN ", s.IBAN), nonEmpty("BIC ", s.BIC)}
		if s.HideFooterBank {
			bank = nil
		}
		p.SetY(-28)
		p.SetDrawColor(200, 200, 200)
		p.Line(left, p.GetY(), left+width, p.GetY())
		p.Ln(2)
		p.SetFont("Sans", "", 7)
		gray()
		cols := [][]string{
			{s.CompanyName, s.Owner, s.Street, strings.TrimSpace(s.Zip + " " + s.City)},
			{nonEmpty("Tel. ", s.Phone), s.Email, s.Website},
			bank,
			{nonEmpty("Steuernr. ", s.TaxNumber), nonEmpty("USt-IdNr. ", s.VatID), s.Register},
		}
		y := p.GetY()
		w := width / 4
		for i, c := range cols {
			p.SetXY(left+float64(i)*w, y)
			p.MultiCell(w, 3.3, tr(joinNonEmpty(c, "\n")), "", "L", false)
		}
		p.SetXY(left, -10)
		p.CellFormat(width, 4, tr(fmt.Sprintf("%s %s · Seite %d von {nb}", title, number, p.PageNo())), "", 0, "R", false, 0, "")
		black()
	})

	p.SetHeaderFunc(func() {
		if bgFirst && p.PageNo() == 1 {
			p.ImageOptions("letterhead1", 0, 0, 210, 297, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
		} else if bgFollow && p.PageNo() > 1 {
			p.ImageOptions("letterhead2", 0, 0, 210, 297, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
		}
		if draft {
			p.SetFont("Sans", "B", 90)
			p.SetTextColor(235, 235, 235)
			p.TransformBegin()
			p.TransformRotate(45, 105, 160)
			p.Text(45, 190, "ENTWURF")
			p.TransformEnd()
			black()
		}
		if p.PageNo() > 1 && !s.HideHeader {
			p.SetY(15)
			p.SetFont("Sans", "", 8)
			gray()
			p.CellFormat(width, 4, tr(s.CompanyName+" · "+title+" "+number), "", 1, "R", false, 0, "")
			black()
			p.SetY(25)
		}
	})

	p.AddPage()

	// Briefkopf: Logo links oben, Firmendaten rechts
	if s.Logo != nil && s.Logo.Width > 0 && s.Logo.Height > 0 {
		w, h := LogoSize(s.Logo.Width, s.Logo.Height)
		opt := fpdf.ImageOptions{ImageType: "PNG"}
		p.RegisterImageOptionsReader("logo", opt, bytes.NewReader(s.Logo.PNG))
		p.ImageOptions("logo", left, 12, w, h, false, opt, 0, "")
	}
	if !s.HideHeader {
		p.SetFont("Sans", "B", 15)
		p.SetXY(left, 15)
		p.CellFormat(width, 7, tr(s.CompanyName), "", 1, "R", false, 0, "")
		p.SetFont("Sans", "", 8.5)
		gray()
		for _, l := range []string{s.Street, strings.TrimSpace(s.Zip + " " + s.City), s.Email, s.Phone} {
			if l != "" {
				p.CellFormat(width, 4, tr(l), "", 1, "R", false, 0, "")
			}
		}
		black()
	}

	// Anschriftfeld (DIN 5008 Form B: 45 mm von oben)
	p.SetXY(left, 47)
	if !s.HideSenderLine {
		p.SetFont("Sans", "U", 7)
		gray()
		p.CellFormat(85, 4, tr(joinNonEmpty([]string{s.CompanyName, s.Street, strings.TrimSpace(s.Zip + " " + s.City)}, " · ")), "", 1, "L", false, 0, "")
		black()
	} else {
		p.SetXY(left, 51)
	}
	p.SetFont("Sans", "", 10.5)
	p.SetX(left)
	p.MultiCell(85, 5, tr(joinNonEmpty(addr, "\n")), "", "L", false)

	// Infoblock rechts
	y := 52.0
	for _, e := range info {
		p.SetXY(125, y)
		p.SetFont("Sans", "", 8.5)
		gray()
		p.CellFormat(28, 5, tr(e.k), "", 0, "L", false, 0, "")
		black()
		p.SetFont("Sans", "", 9)
		p.CellFormat(42, 5, tr(e.v), "", 0, "R", false, 0, "")
		y += 5
	}
	return l
}

// Fonts liefert die Schrift der Dokumente (normal, fett): eingebaut Go Sans oder Go Mono (BSD-Lizenz) oder die
// hochgeladene TrueType-Schrift (ohne fetten Schnitt dient der normale auch als fett).
func Fonts(s store.Settings) (regular, bold []byte) {
	switch s.Font {
	case "mono":
		return gomono.TTF, gomonobold.TTF
	case "custom":
		if d := s.Design; d != nil && d.FontRegular != nil && len(d.FontRegular.Data) > 0 {
			if d.FontBold != nil && len(d.FontBold.Data) > 0 {
				return d.FontRegular.Data, d.FontBold.Data
			}
			return d.FontRegular.Data, d.FontRegular.Data
		}
	}
	return goregular.TTF, gobold.TTF
}

// CheckFontPDF prüft, ob sich eine Schrift in ein PDF einbetten lässt (der PDF-Erzeuger verträgt nicht jede
// TrueType-Datei). Ergänzt store.CheckFont beim Hochladen.
func CheckFontPDF(data []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("Schrift nicht verwendbar: %v", r)
		}
	}()
	p := fpdf.New("P", "mm", "A4", "")
	p.AddUTF8FontFromBytes("Test", "", data)
	p.AddPage()
	p.SetFont("Test", "", 10)
	p.MultiCell(100, 5, "Rechnung Nr. RE-2026-0001 · Gesamtbetrag 1.234,56 € · Größe × Menge – § 19 UStG ÄÖÜäöüß", "", "L", false)
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return fmt.Errorf("Schrift nicht verwendbar: %v", err)
	}
	return nil
}

// Platz für das Logo im Briefkopf: zwischen Seitenrand oben und Absenderzeile des Anschriftfelds (47 mm).
const (
	LogoMaxW = 60.0 // mm
	LogoMaxH = 24.0 // mm
)

// LogoSize skaliert ein Logo mit w × h Pixeln unter Erhalt des Seitenverhältnisses in den Logo-Bereich.
func LogoSize(w, h int) (float64, float64) {
	sw, sh := LogoMaxW, LogoMaxW*float64(h)/float64(w)
	if sh > LogoMaxH {
		sw, sh = LogoMaxH*float64(w)/float64(h), LogoMaxH
	}
	return sw, sh
}
