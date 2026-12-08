package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"billbird/internal/money"
	"billbird/internal/store"
)

type preset struct {
	Key, Label string
}

// period wertet die Zeitraumwahl aus (Standard: laufendes Jahr bis heute).
func period(q url.Values, now time.Time) (key, label string, from, to time.Time) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	today := day(now.Year(), now.Month(), now.Day())
	qStart := func(t time.Time) time.Time { return day(t.Year(), time.Month((int(t.Month())-1)/3*3+1), 1) }
	key = q.Get("z")
	switch key {
	case "vorjahr":
		y := today.Year() - 1
		return key, fmt.Sprint(y), day(y, 1, 1), day(y, 12, 31)
	case "12m":
		f := day(today.Year(), today.Month(), 1).AddDate(0, -11, 0)
		return key, "Letzte 12 Monate", f, today
	case "quartal":
		f := qStart(today)
		return key, fmt.Sprintf("Q%d/%d", (int(f.Month())+2)/3, f.Year()), f, today
	case "vorquartal":
		f := qStart(today).AddDate(0, -3, 0)
		return key, fmt.Sprintf("Q%d/%d", (int(f.Month())+2)/3, f.Year()), f, f.AddDate(0, 3, -1)
	case "monat":
		f := day(today.Year(), today.Month(), 1)
		return key, store.MonthName(f), f, today
	case "vormonat":
		f := day(today.Year(), today.Month(), 1).AddDate(0, -1, 0)
		return key, store.MonthName(f), f, f.AddDate(0, 1, -1)
	case "frei":
		f, e1 := time.Parse("2006-01-02", q.Get("von"))
		t, e2 := time.Parse("2006-01-02", q.Get("bis"))
		if e1 == nil && e2 == nil && !t.Before(f) && t.Sub(f) < 11*366*24*time.Hour {
			return key, f.Format("02.01.2006") + " – " + t.Format("02.01.2006"), f, t
		}
	}
	if len(key) == 5 && key[0] == 'y' {
		if y, err := strconv.Atoi(key[1:]); err == nil && y > 2000 && y <= today.Year() {
			to := day(y, 12, 31)
			if y == today.Year() {
				to = today
			}
			return key, fmt.Sprint(y), day(y, 1, 1), to
		}
	}
	return "jahr", fmt.Sprintf("%d bis heute", today.Year()), day(today.Year(), 1, 1), today
}

func presets(now time.Time) []preset {
	p := []preset{{"jahr", "Dieses Jahr"}, {"vorjahr", "Letztes Jahr"}, {"12m", "Letzte 12 Monate"},
		{"quartal", "Dieses Quartal"}, {"vorquartal", "Letztes Quartal"}, {"monat", "Dieser Monat"}, {"vormonat", "Letzter Monat"}}
	for y := now.Year() - 2; y >= now.Year()-6; y-- {
		p = append(p, preset{fmt.Sprintf("y%d", y), fmt.Sprint(y)})
	}
	return append(p, preset{"frei", "Freier Zeitraum …"})
}

// Delta ist eine Veränderung gegenüber dem Vergleichszeitraum.
type Delta struct {
	Text  string // „+12 %“
	Class string // good | bad | flat
	Icon  string
	Has   bool
}

func delta(cur, prev int64, upIsGood bool) Delta {
	if prev == 0 {
		return Delta{}
	}
	ap := prev
	if ap < 0 {
		ap = -ap
	}
	pct := money.RoundDiv((cur-prev)*100, ap) // ganze Prozent
	d := Delta{Has: true, Text: fmt.Sprintf("%+d %%", pct), Class: "flat", Icon: "arrow-right"}
	switch {
	case pct > 0:
		d.Icon, d.Class = "trending-up", "bad"
		if upIsGood {
			d.Class = "good"
		}
	case pct < 0:
		d.Icon, d.Class = "trending-down", "good"
		if upIsGood {
			d.Class = "bad"
		}
	}
	return d
}

func (s *Server) reportsPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	now := time.Now().In(store.Loc)
	key, label, from, to := period(r.URL.Query(), now)
	rep, err := s.st.BuildReport(from, to, settings.SmallBusiness)
	if err != nil {
		return err
	}
	exp, err := s.st.ExpectedIncome(now)
	if err != nil {
		return err
	}
	recurring, err := s.st.RecurringCosts(now, settings.SmallBusiness)
	if err != nil {
		return err
	}
	var recurringSum int64
	for _, c := range recurring {
		recurringSum += c.MonthlyCents
	}
	data := map[string]any{
		"R": rep, "Key": key, "Label": label, "Presets": presets(now), "From": rep.From, "To": rep.To,
		"Settings": settings, "Expected": exp, "Recurring": recurring, "RecurringSum": recurringSum,
		"DIncome": delta(rep.Income, rep.PrevIncome, true), "DExpense": delta(rep.Expense, rep.PrevExpense, false),
		"DProfit": delta(rep.Profit, rep.PrevProfit, true),
	}
	if settings.SmallBusiness {
		ku, err := s.st.SmallBusinessStatus(now)
		if err != nil {
			return err
		}
		data["KU"] = ku
		data["KUMeter"] = meter(ku.Revenue, ku.Projected, ku.Limit, ku.Status)
	}

	labels, long := make([]string, len(rep.Buckets)), make([]string, len(rep.Buckets))
	inc, out, cum, prevCum := make([]int64, len(rep.Buckets)), make([]int64, len(rep.Buckets)), make([]int64, len(rep.Buckets)), make([]int64, len(rep.Buckets))
	for i, b := range rep.Buckets {
		labels[i], long[i] = b.Label, b.LongLabel
		inc[i], out[i], cum[i], prevCum[i] = b.Income, b.Expense, b.Cum, b.PrevCum
	}
	data["Columns"] = columnChart("Einnahmen und Ausgaben", labels, long,
		[]series{{"Einnahmen", "s-inc", inc}, {"Ausgaben", "s-exp", out}},
		func(i int) []tipRow {
			return []tipRow{{"s-profit", "Gewinn", money.EUR(rep.Buckets[i].Profit)}}
		})
	lines := []series{{"Gewinn kumuliert", "s-profit", cum}}
	if len(rep.Buckets) > 0 && rep.Buckets[0].HasPrev {
		lines = append(lines, series{"Vorjahreszeitraum", "s-prev", prevCum})
	}
	data["Cumulative"] = lineChart("Kumulierter Gewinn", labels, long, lines)
	catHref := func(sh store.Share) string {
		if sh.Key == "" {
			return ""
		}
		return "/reports/kategorie?k=" + url.QueryEscape(sh.Key) + "&z=frei&von=" + rep.From + "&bis=" + rep.To
	}
	data["IncomeCats"] = hbarChart("Einnahmen nach Kategorie", "s-inc", rep.IncomeByCat, catHref)
	data["ExpenseCats"] = hbarChart("Ausgaben nach Kategorie", "s-exp", rep.ExpenseByCat, catHref)
	data["Customers"] = hbarChart("Umsatz nach Kunde", "s-inc", rep.ByCustomer, nil)
	data["Suppliers"] = hbarChart("Ausgaben nach Lieferant", "s-exp", rep.BySupplier, nil)
	return s.render(w, rs, "reports", Page{Title: "Auswertungen", Nav: "reports", Data: data})
}

// categoryReport zeigt eine Kategorie im Detail: Verlauf und alle Buchungen.
func (s *Server) categoryReport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	q := r.URL.Query()
	cat, ok := s.st.Category(q.Get("k"))
	if !ok {
		return notFound()
	}
	if y := q.Get("jahr"); y != "" && q.Get("z") == "" { // Link aus der EÜR
		q.Set("z", "y"+y)
		if y == fmt.Sprint(time.Now().Year()) {
			q.Set("z", "jahr")
		}
	}
	now := time.Now().In(store.Loc)
	key, label, from, to := period(q, now)
	flows, err := s.st.CategoryFlows(cat.Key, from.Format("2006-01-02"), to.Format("2006-01-02"), settings.SmallBusiness)
	if err != nil {
		return err
	}
	rep, err := s.st.BuildReport(from, to, settings.SmallBusiness)
	if err != nil {
		return err
	}
	// Verlauf nur dieser Kategorie in den Abschnitten des Berichts
	vals := make([]int64, len(rep.Buckets))
	labels, long := make([]string, len(rep.Buckets)), make([]string, len(rep.Buckets))
	var total int64
	for i, b := range rep.Buckets {
		labels[i], long[i] = b.Label, b.LongLabel
	}
	for _, f := range flows {
		total += f.Cents
		for i := len(rep.Buckets) - 1; i >= 0; i-- {
			if f.Date >= rep.Buckets[i].Start {
				vals[i] += f.Cents
				break
			}
		}
	}
	class, name := "s-exp", "Ausgaben"
	if cat.Kind == "income" {
		class, name = "s-inc", "Einnahmen"
	}
	return s.render(w, rs, "category_report", Page{Title: cat.Label, Nav: "reports", Data: map[string]any{
		"Cat": cat, "Flows": flows, "Total": total, "Key": key, "Label": label, "Presets": presets(now),
		"From": from.Format("2006-01-02"), "To": to.Format("2006-01-02"),
		"Chart": columnChart(cat.Label, labels, long, []series{{name, class, vals}}, nil),
	}})
}
