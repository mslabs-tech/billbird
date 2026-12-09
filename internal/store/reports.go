package store

import (
	"billbird/internal/money"
	"sort"
	"strings"
	"time"
)

// Auswertungen nach dem Zufluss-/Abflussprinzip wie die EÜR: maßgeblich ist das
// Zahlungsdatum. Beträge netto, als Kleinunternehmer brutto – je Vorgang wie in der EÜR (Rechnung nach ihrem
// Kennzeichen, Beleg nach dem Status am Belegdatum). Umsatzsteuer-
// Zahlungen/-Erstattungen und Anlagegüter (Abschreibung) bleiben außen vor.

// Flow ist ein einzelner Zu- oder Abfluss.
type Flow struct {
	Date     string // YYYY-MM-DD (Zahlungsdatum)
	Kind     string // income | expense
	Cents    int64  // positiv = Einnahme bzw. Ausgabe, negativ = Storno/Gutschrift
	Category string
	Party    string // Kunde bzw. Lieferant
	Source   string // invoice | receipt
	ID       int64
}

// Flows liefert alle Zahlungen im Zeitraum [from, to] (jeweils YYYY-MM-DD).
func (s *Store) Flows(from, to string) ([]Flow, error) {
	tl, err := s.SmallBusinessTimeline()
	if err != nil {
		return nil, err
	}
	var out []Flow
	rows, err := s.db.Query(`SELECT i.id, p.paid_on, p.net_cents, p.amount_cents, i.category, i.cust_name, i.small_business
		FROM invoice_payments p JOIN invoices i ON i.id = p.invoice_id
		WHERE i.finalized_at IS NOT NULL AND p.paid_on BETWEEN ? AND ?`, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var f Flow
		var net, gross int64
		var smallBusiness bool
		if err := rows.Scan(&f.ID, &f.Date, &net, &gross, &f.Category, &f.Party, &smallBusiness); err != nil {
			rows.Close()
			return nil, err
		}
		f.Date, f.Kind, f.Source, f.Cents = f.Date[:10], "income", "invoice", net
		if smallBusiness {
			f.Cents = gross
		}
		if f.Category == "" {
			f.Category = PosRevenue
		}
		out = append(out, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cats, err := s.CategoryMap()
	if err != nil {
		return nil, err
	}
	rows, err = s.db.Query(`SELECT id, paid_at, kind, net_cents, gross_cents, category, supplier, receipt_date FROM receipts
		WHERE paid_at <> '' AND substr(paid_at,1,10) BETWEEN ? AND ?`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Flow
		var net, gross int64
		var date string
		if err := rows.Scan(&f.ID, &f.Date, &f.Kind, &net, &gross, &f.Category, &f.Party, &date); err != nil {
			return nil, err
		}
		smallBusiness := tl.At(date)
		c := cats[f.Category]
		if c.Asset || c.PosKey == "ust_zahlung" || c.PosKey == "ust_erstattung" {
			continue
		}
		f.Date, f.Source, f.Cents = f.Date[:10], "receipt", net
		if smallBusiness || c.NoInputTax {
			f.Cents = gross
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Bucket ist ein Abschnitt (Monat oder Woche) einer Auswertung.
type Bucket struct {
	Label     string // „Jan“ bzw. „KW 3“
	LongLabel string // „Januar 2026“ bzw. „KW 3 (13.01.–19.01.)“
	Start     string
	Income    int64
	Expense   int64
	Profit    int64
	Cum       int64 // kumulierter Gewinn bis einschließlich dieses Abschnitts
	PrevCum   int64 // kumulierter Gewinn im Vergleichszeitraum
	HasPrev   bool
}

// Share ist ein Anteil (Kategorie, Kunde, Lieferant).
type Share struct {
	Key   string
	Label string
	Cents int64
	Count int
	Pct   int // Anteil in Prozent (gerundet)
}

// Report fasst einen Zeitraum zusammen.
type Report struct {
	From, To         string
	Weekly           bool
	Income, Expense  int64
	Profit           int64
	MarginPct        int
	PrevFrom, PrevTo string
	PrevIncome       int64
	PrevExpense      int64
	PrevProfit       int64
	Buckets          []Bucket
	IncomeByCat      []Share
	ExpenseByCat     []Share
	ByCustomer       []Share
	BySupplier       []Share
	InvoicesPaid     int
	AvgPayDays       int // Ø Tage von Rechnungsdatum bis Zahlung
	PaidOnTimePct    int
}

var monthShort = []string{"Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"}
var monthLong = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}

// BuildReport wertet [from, to] aus und vergleicht mit demselben Zeitraum im Vorjahr.
func (s *Store) BuildReport(from, to time.Time) (*Report, error) {
	r := &Report{From: from.Format("2006-01-02"), To: to.Format("2006-01-02")}
	pf, pt := shiftYears(from, -1, false), shiftYears(to, -1, true)
	r.PrevFrom, r.PrevTo = pf.Format("2006-01-02"), pt.Format("2006-01-02")
	flows, err := s.Flows(r.From, r.To)
	if err != nil {
		return nil, err
	}
	prev, err := s.Flows(r.PrevFrom, r.PrevTo)
	if err != nil {
		return nil, err
	}
	cats, err := s.CategoryMap()
	if err != nil {
		return nil, err
	}

	// Abschnitte: bis gut zwei Monate wochenweise, sonst monatlich
	r.Weekly = to.Sub(from) <= 62*24*time.Hour
	var starts []time.Time
	if r.Weekly {
		d := from.AddDate(0, 0, -((int(from.Weekday()) + 6) % 7)) // Montag
		for ; !d.After(to); d = d.AddDate(0, 0, 7) {
			starts = append(starts, d)
		}
	} else {
		for d := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC); !d.After(to); d = d.AddDate(0, 1, 0) {
			starts = append(starts, d)
		}
	}
	idx := func(date string, offsetYears int) int {
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			return -1
		}
		t = shiftYears(t, offsetYears, false)
		for i := len(starts) - 1; i >= 0; i-- {
			if !t.Before(starts[i]) {
				return i
			}
		}
		return -1
	}
	r.Buckets = make([]Bucket, len(starts))
	for i, st := range starts {
		b := &r.Buckets[i]
		b.Start = st.Format("2006-01-02")
		if r.Weekly {
			_, w := st.ISOWeek()
			end := st.AddDate(0, 0, 6)
			b.Label = "KW " + itoa(w)
			b.LongLabel = "KW " + itoa(w) + " (" + st.Format("02.01.") + "–" + end.Format("02.01.") + ")"
		} else {
			b.Label = monthShort[st.Month()-1]
			if st.Month() == 1 || i == 0 {
				b.Label += " " + st.Format("06")
			}
			b.LongLabel = monthLong[st.Month()-1] + " " + st.Format("2006")
		}
	}

	inc, exp := map[string]*Share{}, map[string]*Share{}
	cust, supp := map[string]*Share{}, map[string]*Share{}
	add := func(m map[string]*Share, key, label string, cents int64) {
		sh := m[key]
		if sh == nil {
			sh = &Share{Key: key, Label: label}
			m[key] = sh
		}
		sh.Cents += cents
		sh.Count++
	}
	catLabel := func(k string) string {
		if c, ok := cats[k]; ok {
			return c.Label
		}
		return k
	}
	for _, f := range flows {
		i := idx(f.Date, 0)
		if f.Kind == "income" {
			r.Income += f.Cents
			if i >= 0 {
				r.Buckets[i].Income += f.Cents
			}
			add(inc, f.Category, catLabel(f.Category), f.Cents)
			if f.Source == "invoice" {
				add(cust, strings.ToLower(f.Party), f.Party, f.Cents)
			}
		} else {
			r.Expense += f.Cents
			if i >= 0 {
				r.Buckets[i].Expense += f.Cents
			}
			add(exp, f.Category, catLabel(f.Category), f.Cents)
			name := strings.TrimSpace(f.Party)
			if name == "" {
				name = "ohne Lieferant"
			}
			add(supp, learnName(name), name, f.Cents)
		}
	}
	prevBucket := make([]int64, len(starts))
	for _, f := range prev {
		v := f.Cents
		if f.Kind == "expense" {
			r.PrevExpense += v
			v = -v
		} else {
			r.PrevIncome += v
		}
		if i := idx(f.Date, 1); i >= 0 {
			prevBucket[i] += v
		}
	}
	r.Profit, r.PrevProfit = r.Income-r.Expense, r.PrevIncome-r.PrevExpense
	if r.Income > 0 {
		r.MarginPct = int(money.RoundDiv(r.Profit*100, r.Income))
	}
	var cum, pcum int64
	hasPrev := len(prev) > 0
	for i := range r.Buckets {
		b := &r.Buckets[i]
		b.Profit = b.Income - b.Expense
		cum += b.Profit
		pcum += prevBucket[i]
		b.Cum, b.PrevCum, b.HasPrev = cum, pcum, hasPrev
	}
	r.IncomeByCat = shares(inc, r.Income, 0)
	r.ExpenseByCat = shares(exp, r.Expense, 0)
	r.ByCustomer = shares(cust, r.Income, 8)
	r.BySupplier = shares(supp, r.Expense, 8)

	// Zahlungsverhalten der Kunden: nur tatsächlich bezahlte Rechnungen – ohne Forderungsausfall (nie gezahlt)
	// und ohne Rechnungen über 0 € (nichts zu zahlen)
	var days, onTime int
	rows, err := s.db.Query(`SELECT issue_date, due_date, paid_at FROM invoices i WHERE kind = 'invoice' AND finalized_at IS NOT NULL
		AND paid_at IS NOT NULL AND substr(paid_at,1,10) BETWEEN ? AND ? AND source <> 'bank' AND gross_cents > 0
		AND NOT EXISTS (SELECT 1 FROM invoice_deductions d WHERE d.invoice_id = i.id AND d.kind = 'bad_debt')`, r.From, r.To)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var issue, due, paid string
		rows.Scan(&issue, &due, &paid)
		ti, e1 := time.Parse("2006-01-02", issue)
		tp, e2 := time.Parse("2006-01-02", paid[:10])
		if e1 != nil || e2 != nil {
			continue
		}
		r.InvoicesPaid++
		days += int(tp.Sub(ti).Hours() / 24)
		if due == "" || paid[:10] <= due {
			onTime++
		}
	}
	if r.InvoicesPaid > 0 {
		r.AvgPayDays = (days + r.InvoicesPaid/2) / r.InvoicesPaid
		r.PaidOnTimePct = onTime * 100 / r.InvoicesPaid
	}
	return r, rows.Err()
}

// shiftYears verschiebt um years Jahre, ohne in den Folgemonat zu rutschen: Der 29.02. wird im Nicht-Schaltjahr
// zum 28.02. (AddDate machte daraus den 01.03.). Mit monthEnd bleibt ein Monatsletzter ein Monatsletzter
// (28.02.2027 → 29.02.2028), damit Vergleichszeiträume ganze Monate umfassen.
func shiftYears(t time.Time, years int, monthEnd bool) time.Time {
	y, m, d := t.Date()
	last := func(y int) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }
	if monthEnd && d == last(y) {
		d = 31
	}
	y += years
	d = min(d, last(y))
	return time.Date(y, m, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

// shares sortiert absteigend; mit limit > 0 wird der Rest zu „Sonstige“.
func shares(m map[string]*Share, total int64, limit int) []Share {
	out := make([]Share, 0, len(m))
	for _, s := range m {
		if s.Cents != 0 {
			out = append(out, *s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cents != out[j].Cents {
			return out[i].Cents > out[j].Cents
		}
		return out[i].Label < out[j].Label
	})
	if limit > 0 && len(out) > limit {
		rest := Share{Key: "", Label: "Sonstige"}
		for _, s := range out[limit-1:] {
			rest.Cents += s.Cents
			rest.Count += s.Count
		}
		out = append(out[:limit-1], rest)
	}
	for i := range out {
		if total > 0 {
			out[i].Pct = int((out[i].Cents*100 + total/2) / total)
		}
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// RecurringCost ist eine regelmäßig wiederkehrende Ausgabe (z. B. Hosting, Software-Abo).
type RecurringCost struct {
	Label        string
	Category     string
	Months       int   // Monate mit Zahlung in den letzten 12 Monaten
	Total        int64 // Summe der letzten 12 Monate
	MonthlyCents int64 // Ø pro Monat
	Last         string
}

// RecurringCosts erkennt Lieferanten, an die in mindestens drei verschiedenen der
// letzten zwölf Monate gezahlt wurde.
func (s *Store) RecurringCosts(asOf time.Time) ([]RecurringCost, error) {
	from := shiftYears(asOf, -1, false).AddDate(0, 0, 1) // zwölf volle Monate, auch ab einem 29.02.
	flows, err := s.Flows(from.Format("2006-01-02"), asOf.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	cats, err := s.CategoryMap()
	if err != nil {
		return nil, err
	}
	type acc struct {
		label, cat, last string
		months           map[string]bool
		total            int64
		catCount         map[string]int
	}
	m := map[string]*acc{}
	for _, f := range flows {
		if f.Kind != "expense" || strings.TrimSpace(f.Party) == "" {
			continue
		}
		k := learnName(f.Party)
		a := m[k]
		if a == nil {
			a = &acc{label: f.Party, months: map[string]bool{}, catCount: map[string]int{}}
			m[k] = a
		}
		a.months[f.Date[:7]] = true
		a.total += f.Cents
		a.catCount[f.Category]++
		if f.Date > a.last {
			a.last, a.label = f.Date, f.Party
		}
	}
	var out []RecurringCost
	for _, a := range m {
		if len(a.months) < 3 {
			continue
		}
		best := ""
		for c, n := range a.catCount {
			if best == "" || n > a.catCount[best] {
				best = c
			}
		}
		label := best
		if c, ok := cats[best]; ok {
			label = c.Label
		}
		out = append(out, RecurringCost{Label: a.label, Category: label, Months: len(a.months), Total: a.total,
			MonthlyCents: money.RoundDiv(a.total, 12), Last: a.last})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MonthlyCents > out[j].MonthlyCents })
	return out, nil
}

// SmallBusinessCheck: Umsatzgrenzen für Kleinunternehmer (§ 19 UStG, ab 2025:
// Vorjahr höchstens 25.000 €, laufendes Jahr höchstens 100.000 €).
type SmallBusinessCheck struct {
	Year         int
	Revenue      int64 // laufendes Jahr, vereinnahmt
	PrevRevenue  int64
	Projected    int64 // hochgerechnet auf das ganze Jahr
	Limit        int64 // 25.000 € (Grenze für das Folgejahr)
	HardLimit    int64 // 100.000 € (laufendes Jahr)
	Pct          int   // Revenue / Limit
	ProjectedPct int
	PrevOver     bool
	Status       string // ok | warn | over
}

func (s *Store) SmallBusinessStatus(now time.Time) (*SmallBusinessCheck, error) {
	y := now.Year()
	c := &SmallBusinessCheck{Year: y, Limit: 25_000_00, HardLimit: 100_000_00}
	// Gesamtumsatz (vereinnahmt): Rechnungen inkl. Stornos und sonstige Einnahmen, ohne Erstattungen vom
	// Finanzamt – ohne Umsatzsteuer (als Kleinunternehmer ist brutto = netto; nach einem Wechsel zählt die
	// ausgewiesene Steuer nicht mit).
	sum := func(from, to string) (int64, error) {
		var inv, rec int64
		err := s.db.QueryRow(`SELECT COALESCE(SUM(net_cents),0) FROM invoice_payments WHERE paid_on BETWEEN ? AND ?`, from, to).Scan(&inv)
		if err != nil {
			return 0, err
		}
		err = s.db.QueryRow(`SELECT COALESCE(SUM(r.net_cents),0) FROM receipts r JOIN categories c ON c.key = r.category
			WHERE r.kind = 'income' AND c.position <> 'ust_erstattung' AND r.paid_at <> '' AND substr(r.paid_at,1,10) BETWEEN ? AND ?`, from, to).Scan(&rec)
		return inv + rec, err
	}
	var err error
	if c.Revenue, err = sum(itoa(y)+"-01-01", now.Format("2006-01-02")); err != nil {
		return nil, err
	}
	if c.PrevRevenue, err = sum(itoa(y-1)+"-01-01", itoa(y-1)+"-12-31"); err != nil {
		return nil, err
	}
	// Hochrechnung aufs Jahr (ganzzahlig); in den ersten zwei Wochen nicht aussagekräftig
	day, days := int64(now.YearDay()), int64(time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC).YearDay())
	c.Projected = c.Revenue
	if day >= 14 {
		c.Projected = money.RoundDiv(c.Revenue*days, day)
	}
	c.Pct = int(c.Revenue * 100 / c.Limit)
	c.ProjectedPct = int(c.Projected * 100 / c.Limit)
	c.PrevOver = c.PrevRevenue > c.Limit
	switch {
	case c.Revenue > c.HardLimit:
		c.Status = "hard" // ab Überschreiten sofort Regelbesteuerung
	case c.Revenue > c.Limit || c.PrevOver:
		c.Status = "over"
	case c.ProjectedPct >= 90:
		c.Status = "warn"
	default:
		c.Status = "ok"
	}
	return c, nil
}

// Expected sind erwartete Zahlungseingänge (offene Rechnungen nach Fälligkeit).
type Expected struct {
	Overdue  int64
	Next30   int64
	Later    int64
	Count    int
	NextDate string
}

func (s *Store) ExpectedIncome(now time.Time) (*Expected, error) {
	e := &Expected{}
	today, in30 := now.Format("2006-01-02"), now.AddDate(0, 0, 30).Format("2006-01-02")
	rows, err := s.db.Query("SELECT i.due_date, i.gross_cents - " + paidSQL + " FROM invoices i WHERE i.status = 'open' AND i.kind = 'invoice' ORDER BY i.due_date")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var due string
		var v int64
		rows.Scan(&due, &v)
		e.Count++
		switch {
		case due != "" && due < today:
			e.Overdue += v
		case due == "" || due <= in30:
			e.Next30 += v
			if e.NextDate == "" {
				e.NextDate = due
			}
		default:
			e.Later += v
		}
	}
	return e, rows.Err()
}

// CategoryFlows liefert alle Zahlungen einer Kategorie im Zeitraum (für die Detailseite).
func (s *Store) CategoryFlows(key, from, to string) ([]Flow, error) {
	all, err := s.Flows(from, to)
	if err != nil {
		return nil, err
	}
	var out []Flow
	for _, f := range all {
		if f.Category == key {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out, nil
}

// MonthName: „Dezember 2026“.
func MonthName(t time.Time) string { return monthLong[t.Month()-1] + " " + t.Format("2006") }
