package invoice

import (
	"bytes"
	"fmt"
	"time"

	"billbird/internal/money"
	"billbird/internal/pdfa"
	"billbird/internal/store"
)

// RenderTimesheet zeichnet den Stundennachweis zu einer Rechnung: alle mit ihr abgerechneten Zeiteinträge mit
// erfasster und berechneter Dauer (nach Abrechnungstakt). Gleiches Briefformat wie die Rechnung, PDF/A-3b.
func RenderTimesheet(ts *store.Timesheet, s store.Settings, draft bool) ([]byte, error) {
	raw, err := renderTimesheet(ts, s, draft, nil)
	if err != nil {
		return nil, err
	}
	return pdfa.Convert(raw, pdfa.Meta{Title: "Stundennachweis zur Rechnung " + ts.Invoice.Number, Author: s.CompanyName,
		Created: createdAt(ts.Invoice.FinalizedAt)})
}

// hours zeigt Minuten als Stunden:Minuten und Dezimalstunden („1:30 (1,5)“).
func hours(m int64) string {
	return fmt.Sprintf("%s (%s)", store.FormatMinutes(m), money.FormatTrim(store.HoursMilli(m), 3))
}

func renderTimesheet(ts *store.Timesheet, s store.Settings, draft bool, sink func(string)) ([]byte, error) {
	inv := ts.Invoice
	number := inv.Number
	if number == "" {
		number = "(Entwurf)"
	}
	info := []kv{{"Rechnung Nr.", number}, {"Rechnungsdatum", germanDate(orToday(inv.IssueDate))}}
	if inv.CustNumber != "" {
		info = append(info, kv{"Kundennummer", inv.CustNumber})
	}
	from, to := ts.Entries[0].Date, ts.Entries[len(ts.Entries)-1].Date
	if from == to {
		info = append(info, kv{"Leistungsdatum", germanDate(from)})
	} else {
		info = append(info, kv{"Zeitraum", germanDate(from) + " – " + germanDate(to)})
	}
	l := newLetter(s, "Stundennachweis", "zu "+number, recipient(inv), info, draft, sink)
	p, tr, gray, black := l.p, l.tr, l.gray, l.black
	if inv.FinalizedAt != "" {
		if t, err := time.Parse(time.RFC3339, inv.FinalizedAt); err == nil {
			p.SetCreationDate(t)
			p.SetModificationDate(t)
		}
	}

	p.SetXY(left, 105)
	p.SetFont("Sans", "B", 13)
	p.MultiCell(width, 6, tr("Stundennachweis zur Rechnung "+number), "", "L", false)
	p.Ln(1)
	p.SetFont("Sans", "", 10)
	p.MultiCell(width, 5, tr("Projekt: "+ts.ProjectName), "", "L", false)
	if ts.IncrementMinutes > 1 {
		gray()
		p.SetFont("Sans", "", 9)
		p.MultiCell(width, 4.5, tr(fmt.Sprintf("Abgerechnet im %d-Minuten-Takt: jeder Eintrag ist auf volle %d Minuten aufgerundet.", ts.IncrementMinutes, ts.IncrementMinutes)), "", "L", false)
		black()
	}
	p.Ln(3)

	type col struct {
		t     string
		w     float64
		align string
	}
	cols := []col{{"Datum", 22, "L"}, {"Tätigkeit", 103, "L"}, {"Erfasst", 25, "R"}, {"Berechnet", 25, "R"}}
	header := func() {
		p.SetFont("Sans", "B", 9)
		p.SetFillColor(240, 242, 245)
		for _, c := range cols {
			p.CellFormat(c.w, 7, tr(c.t), "", 0, c.align, true, 0, "")
		}
		p.Ln(-1)
		p.SetFont("Sans", "", 9.5)
	}
	header()
	_, pageH := p.GetPageSize()
	for _, e := range ts.Entries {
		desc := e.Note
		if e.TaskTitle != "" {
			if desc != "" {
				desc = e.TaskTitle + ": " + desc
			} else {
				desc = e.TaskTitle
			}
		}
		if desc == "" {
			desc = "–"
		}
		lines := p.SplitLines([]byte(tr(desc)), cols[1].w-2)
		h := float64(len(lines))*4.6 + 2.4
		if p.GetY()+h > pageH-38 {
			p.AddPage()
			header()
		}
		y0 := p.GetY()
		vals := []string{germanDate(e.Date), "", store.FormatMinutes(e.Minutes), store.FormatMinutes(store.RoundUpMinutes(e.Minutes, ts.IncrementMinutes))}
		x := left
		for i, c := range cols {
			p.SetXY(x, y0+1.2)
			if i == 1 {
				p.MultiCell(c.w-2, 4.6, tr(desc), "", "L", false)
			} else {
				p.CellFormat(c.w, 4.6, tr(vals[i]), "", 0, c.align, false, 0, "")
			}
			x += c.w
		}
		p.SetY(y0 + h)
		p.SetDrawColor(225, 225, 225)
		p.Line(left, p.GetY(), left+width, p.GetY())
	}

	p.Ln(3)
	if p.GetY() > pageH-50 {
		p.AddPage()
	}
	row := func(label, value string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		p.SetFont("Sans", style, 10)
		p.SetX(left + width - 115)
		p.CellFormat(75, 5.5, tr(label), "", 0, "L", false, 0, "")
		p.CellFormat(40, 5.5, tr(value), "", 1, "R", false, 0, "")
	}
	row(fmt.Sprintf("Erfasst (%d Einträge)", len(ts.Entries)), hours(ts.Minutes)+" Std.", false)
	row("Berechnet", hours(ts.BilledMinutes)+" Std.", true)
	p.Ln(4)
	gray()
	p.SetFont("Sans", "", 8.5)
	p.MultiCell(width, 4.2, tr("Angaben in Stunden:Minuten, in Klammern als Dezimalstunden wie auf der Rechnung. "+
		"Dieser Nachweis ist eine Anlage zur Rechnung "+number+"; maßgeblich für die Beträge ist die Rechnung."), "", "L", false)
	black()

	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
