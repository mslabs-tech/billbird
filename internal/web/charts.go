package web

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"math"
	"strings"

	"billbird/internal/money"
	"billbird/internal/store"
)

// Diagramme als serverseitiges SVG (keine Bibliothek, CSP-tauglich). Farben
// kommen ausschließlich über CSS-Klassen (app.css: --viz-*), Tooltips über
// data-tip (app.js, textContent). Jede Grafik hat eine Tabellenansicht.

const (
	vizW      = 960.0 // entspricht etwa der Breite im Inhaltsbereich: Schrift bleibt ~1:1
	hbarW     = 520.0 // Balken für halbbreite Karten
	vizLeft   = 64.0  // Platz für die Y-Achse
	vizRight  = 16.0
	vizTop    = 14.0
	vizBottom = 30.0
)

type series struct {
	Name   string
	Class  string // s-inc | s-exp | s-profit | s-prev
	Values []int64
}

type tipRow struct {
	Class string `json:"c"`
	Label string `json:"l"`
	Value string `json:"v"`
}

type tip struct {
	Title string   `json:"t"`
	Rows  []tipRow `json:"r"`
}

func tipAttr(t tip) string {
	b, _ := json.Marshal(t)
	return html.EscapeString(string(b))
}

// niceScale liefert Achsenbereich und Schrittweite mit runden Werten.
func niceScale(lo, hi int64) (min, max, step float64) {
	if lo > 0 {
		lo = 0
	}
	if hi < 0 {
		hi = 0
	}
	span := float64(hi - lo)
	if span == 0 {
		span = 100_00
	}
	raw := span / 4
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if m*mag >= raw {
			step = m * mag
			break
		}
	}
	min = math.Floor(float64(lo)/step) * step
	max = math.Ceil(float64(hi)/step) * step
	if max == min {
		max = min + step
	}
	return min, max, step
}

// axisLabel: ganze Euro, ab 10.000 kompakt („12 Tsd.“).
func axisLabel(cents float64) string {
	e := cents / 100
	if math.Abs(e) >= 10000 {
		v := e / 1000
		if v == math.Trunc(v) {
			return fmt.Sprintf("%s Tsd.", money.FormatTrim(int64(v)*1000, 3))
		}
		return strings.Replace(fmt.Sprintf("%.1f Tsd.", v), ".", ",", 1)
	}
	return money.FormatTrim(int64(math.Round(e))*1000, 3)
}

func yAxis(b *strings.Builder, min, max, step, plotH float64, y func(float64) float64) {
	for v := min; v <= max+step/2; v += step {
		yy := y(v)
		cls := "grid"
		if v == 0 {
			cls = "base"
		}
		fmt.Fprintf(b, `<line class="%s" x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f"/>`, cls, vizLeft, vizW-vizRight, yy, yy)
		fmt.Fprintf(b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="end">%s</text>`, vizLeft-8, yy+4, html.EscapeString(axisLabel(v)))
	}
	_ = plotH
}

// barPath: Säule mit 4px abgerundetem Datenende, eckig an der Grundlinie.
func barPath(x, w, y0, y1 float64) string {
	h := math.Abs(y1 - y0)
	r := math.Min(4, math.Min(w/2, h))
	if h < 0.5 {
		return ""
	}
	if y1 < y0 { // nach oben
		return fmt.Sprintf("M%.1f %.1fV%.1fQ%.1f %.1f %.1f %.1fH%.1fQ%.1f %.1f %.1f %.1fV%.1fZ",
			x, y0, y1+r, x, y1, x+r, y1, x+w-r, x+w, y1, x+w, y1+r, y0)
	}
	return fmt.Sprintf("M%.1f %.1fV%.1fQ%.1f %.1f %.1f %.1fH%.1fQ%.1f %.1f %.1f %.1fV%.1fZ",
		x, y0, y1-r, x, y1, x+r, y1, x+w-r, x+w, y1, x+w, y1-r, y0)
}

func legend(items []series, line bool) string {
	var b strings.Builder
	b.WriteString(`<div class="legend">`)
	for _, s := range items {
		kind := "bar"
		if line {
			kind = "line"
		}
		fmt.Fprintf(&b, `<span><i class="key %s %s"></i>%s</span>`, kind, s.Class, html.EscapeString(s.Name))
	}
	b.WriteString(`</div>`)
	return b.String()
}

// columnChart: gruppierte Säulen je Abschnitt (z. B. Einnahmen und Ausgaben je Monat).
func columnChart(title string, labels, long []string, ss []series, extra func(i int) []tipRow) template.HTML {
	const h = 290.0
	plotH := h - vizTop - vizBottom
	var lo, hi int64
	for _, s := range ss {
		for _, v := range s.Values {
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	mn, mx, step := niceScale(lo, hi)
	y := func(v float64) float64 { return vizTop + plotH*(mx-v)/(mx-mn) }
	n := len(labels)
	band := (vizW - vizLeft - vizRight) / float64(max(n, 1))
	gap := 2.0
	bw := math.Min(24, (band*0.72-gap*float64(len(ss)-1))/float64(len(ss)))
	group := bw*float64(len(ss)) + gap*float64(len(ss)-1)

	var b strings.Builder
	if len(ss) > 1 { // eine einzelne Reihe braucht keine Legende: der Titel nennt sie
		b.WriteString(legend(ss, false))
	}
	fmt.Fprintf(&b, `<div class="viz-scroll"><svg class="viz" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s">`, vizW, h, html.EscapeString(title))
	yAxis(&b, mn, mx, step, plotH, y)
	every := int(math.Ceil(float64(n) / 12)) // höchstens 12 Beschriftungen
	for i := 0; i < n; i++ {
		x0 := vizLeft + band*float64(i) + (band-group)/2
		for k, s := range ss {
			v := float64(s.Values[i])
			if p := barPath(x0+float64(k)*(bw+gap), bw, y(0), y(v)); p != "" {
				fmt.Fprintf(&b, `<path class="mark %s" d="%s"/>`, s.Class, p)
			}
		}
		if i%every == 0 {
			fmt.Fprintf(&b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="middle">%s</text>`, vizLeft+band*(float64(i)+0.5), h-10, html.EscapeString(labels[i]))
		}
		t := tip{Title: long[i]}
		for _, s := range ss {
			t.Rows = append(t.Rows, tipRow{s.Class, s.Name, money.EUR(s.Values[i])})
		}
		if extra != nil {
			t.Rows = append(t.Rows, extra(i)...)
		}
		fmt.Fprintf(&b, `<rect class="hit" x="%.1f" y="%.1f" width="%.1f" height="%.1f" tabindex="0" data-tip="%s"/>`,
			vizLeft+band*float64(i), vizTop, band, plotH, tipAttr(t))
	}
	b.WriteString(`</svg></div>`)
	return template.HTML(b.String())
}

// lineChart: Linien über die Abschnitte (z. B. kumulierter Gewinn, Vorjahr grau).
func lineChart(title string, labels, long []string, ss []series) template.HTML {
	const h = 260.0
	plotH := h - vizTop - vizBottom
	var lo, hi int64
	for _, s := range ss {
		for _, v := range s.Values {
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	mn, mx, step := niceScale(lo, hi)
	y := func(v float64) float64 { return vizTop + plotH*(mx-v)/(mx-mn) }
	n := len(labels)
	band := (vizW - vizLeft - vizRight - 60) / float64(max(n, 1)) // rechts Platz für das Endlabel
	x := func(i int) float64 { return vizLeft + band*(float64(i)+0.5) }

	var b strings.Builder
	if len(ss) > 1 {
		b.WriteString(legend(ss, true))
	}
	fmt.Fprintf(&b, `<div class="viz-scroll"><svg class="viz" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s">`, vizW, h, html.EscapeString(title))
	yAxis(&b, mn, mx, step, plotH, y)
	every := int(math.Ceil(float64(n) / 12))
	for i := 0; i < n; i += every {
		fmt.Fprintf(&b, `<text class="tick" x="%.1f" y="%.1f" text-anchor="middle">%s</text>`, x(i), h-10, html.EscapeString(labels[i]))
	}
	// Fadenkreuz-Ziele zuerst, damit Linien darüber liegen
	for i := 0; i < n; i++ {
		t := tip{Title: long[i]}
		for _, s := range ss {
			t.Rows = append(t.Rows, tipRow{s.Class, s.Name, money.EUR(s.Values[i])})
		}
		fmt.Fprintf(&b, `<g class="xhair"><line x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f"/><rect class="hit" x="%.1f" y="%.1f" width="%.1f" height="%.1f" tabindex="0" data-tip="%s"/></g>`,
			x(i), x(i), vizTop, vizTop+plotH, x(i)-band/2, vizTop, band, plotH, tipAttr(t))
	}
	for k := len(ss) - 1; k >= 0; k-- { // erste Reihe zuletzt = oben
		s := ss[k]
		var pts []string
		for i, v := range s.Values {
			pts = append(pts, fmt.Sprintf("%.1f,%.1f", x(i), y(float64(v))))
		}
		fmt.Fprintf(&b, `<polyline class="line %s" points="%s"/>`, s.Class, strings.Join(pts, " "))
		if n > 0 && k == 0 {
			last := s.Values[n-1]
			fmt.Fprintf(&b, `<circle class="dot %s" cx="%.1f" cy="%.1f" r="4.5"/>`, s.Class, x(n-1), y(float64(last)))
			fmt.Fprintf(&b, `<text class="endlabel" x="%.1f" y="%.1f">%s</text>`, x(n-1)+10, y(float64(last))+4, html.EscapeString(axisLabel(float64(last))))
		}
	}
	b.WriteString(`</svg></div>`)
	return template.HTML(b.String())
}

// hbarChart: waagerechte Balken für Anteile (eine Reihe, eine Farbe).
func hbarChart(title, class string, items []store.Share, href func(store.Share) string) template.HTML {
	if len(items) == 0 {
		return template.HTML(`<p class="muted">Keine Daten im Zeitraum.</p>`)
	}
	const row, labelW, valueW = 30.0, 170.0, 92.0
	h := row*float64(len(items)) + 6
	var top int64
	for _, it := range items {
		top = max(top, it.Cents)
	}
	plot := hbarW - labelW - valueW
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="viz-scroll"><svg class="viz hbar" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s">`, hbarW, h, html.EscapeString(title))
	for i, it := range items {
		yy := 3 + row*float64(i)
		label := it.Label
		if r := []rune(label); len(r) > 24 {
			label = string(r[:23]) + "…"
		}
		link := ""
		if href != nil {
			link = href(it)
		}
		if link != "" {
			fmt.Fprintf(&b, `<a href="%s">`, html.EscapeString(link))
		}
		fmt.Fprintf(&b, `<text class="rowlabel" x="0" y="%.1f">%s</text>`, yy+row/2+4, html.EscapeString(label))
		if link != "" {
			b.WriteString(`</a>`)
		}
		w := 0.0
		if top > 0 && it.Cents > 0 {
			w = math.Max(2, plot*float64(it.Cents)/float64(top))
		}
		bh := math.Min(18, row-10)
		by := yy + (row-bh)/2
		r := math.Min(4, w/2)
		if w > 0 {
			fmt.Fprintf(&b, `<path class="mark %s" d="M%.1f %.1fH%.1fQ%.1f %.1f %.1f %.1fV%.1fQ%.1f %.1f %.1f %.1fH%.1fZ"/>`, class,
				labelW, by, labelW+w-r, labelW+w, by, labelW+w, by+r, by+bh-r, labelW+w, by+bh, labelW+w-r, by+bh, labelW)
		}
		fmt.Fprintf(&b, `<text class="value" x="%.1f" y="%.1f">%s</text>`, labelW+w+8, yy+row/2+4, html.EscapeString(money.EUR(it.Cents)))
		t := tip{Title: it.Label, Rows: []tipRow{{class, "Betrag", money.EUR(it.Cents)}, {"", "Anteil", fmt.Sprintf("%d %%", it.Pct)}, {"", "Buchungen", fmt.Sprint(it.Count)}}}
		fmt.Fprintf(&b, `<rect class="hit" x="0" y="%.1f" width="%.0f" height="%.0f" tabindex="0" data-tip="%s"/>`, yy, hbarW, row, tipAttr(t))
	}
	b.WriteString(`</svg></div>`)
	return template.HTML(b.String())
}

// meter: Fortschritt zu einer Grenze (Kleinunternehmer). Füllung trägt den Status.
func meter(value, projected, limit int64, status string) template.HTML {
	const h = 44.0
	w := vizW
	pos := func(v int64) float64 { return math.Min(w, w*float64(v)/float64(limit*5/4)) } // Skala bis 125 % der Grenze
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="viz meter %s" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s von %s">`, status, w, h,
		html.EscapeString(money.EUR(value)), html.EscapeString(money.EUR(limit)))
	fmt.Fprintf(&b, `<rect class="track" x="0" y="8" width="%.0f" height="12" rx="6"/>`, w)
	if projected > value {
		fmt.Fprintf(&b, `<rect class="proj" x="0" y="8" width="%.1f" height="12" rx="6"/>`, pos(projected))
	}
	if value > 0 {
		fmt.Fprintf(&b, `<rect class="fill" x="0" y="8" width="%.1f" height="12" rx="6"/>`, math.Max(12, pos(value)))
	}
	lx := pos(limit)
	fmt.Fprintf(&b, `<line class="limit" x1="%.1f" x2="%.1f" y1="2" y2="26"/>`, lx, lx)
	fmt.Fprintf(&b, `<text class="tick" x="%.1f" y="40" text-anchor="middle">Grenze %s</text>`, lx, html.EscapeString(money.EUR(limit)))
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}
