package store

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"billbird/internal/money"
)

// Lernen aus der Vergangenheit: Jede Abbuchung, die einem Beleg zugeordnet oder
// ignoriert wurde, ist ein Beispiel. Für eine neue Buchung zählen frühere
// Buchungen desselben Empfängers (gleiche IBAN oder gleicher Name); gleicher
// Betrag und ähnlicher Verwendungszweck wiegen stärker, neuere Beispiele mehr.
// Korrigiert der Nutzer eine Kategorie, lernt das Programm automatisch mit.

// Suggestion ist ein Vorschlag für eine Bankbuchung.
type Suggestion struct {
	Action        string // receipt | ignore | "" (kein Vorschlag)
	Category      string
	CategoryLabel string
	Supplier      string
	Description   string
	RateBP        int64
	Note          string // bei ignore: Grund aus früheren Buchungen
	Count         int    // Anzahl passender früherer Buchungen
	SharePct      int    // Anteil am Gesamtgewicht in Prozent
	SameAmount    bool   // es gab schon genau diesen Betrag
	Confident     bool   // sicher genug für automatisches Verbuchen
}

// Basis beschreibt, worauf der Vorschlag beruht.
func (s Suggestion) Basis() string {
	if s.Action == "" {
		return ""
	}
	b := fmt.Sprintf("%d× so verbucht", s.Count)
	if s.SameAmount {
		b += ", gleicher Betrag"
	}
	if s.SharePct < 100 {
		b += fmt.Sprintf(", %d %% eindeutig", s.SharePct)
	}
	return b
}

type example struct {
	txID      int64
	date      time.Time
	amount    int64
	name      string // normalisiert
	iban      string
	words     map[string]bool
	outcome   string // "cat:<key>" | "ignore:<note>"
	category  string
	supplier  string
	desc      string
	net, tax  int64
	archived  bool
	catLabel  string
	ignoreTxt string
}

// Learner hält alle Beispiele im Speicher (einmal laden, viele Buchungen bewerten).
type Learner struct {
	examples []example
	byIBAN   map[string][]int
	byName   map[string][]int
}

func (s *Store) Learner() (*Learner, error) {
	rows, err := s.db.Query(`SELECT t.id, t.booking_date, t.amount_cents, t.counterparty, t.counterparty_iban, t.purpose, t.status, t.note,
		COALESCE(r.category,''), COALESCE(r.supplier,''), COALESCE(r.description,''), COALESCE(r.net_cents,0), COALESCE(r.tax_cents,0),
		COALESCE(c.label,''), COALESCE(c.archived,0)
		FROM bank_transactions t
		LEFT JOIN receipts r ON r.id = t.receipt_id
		LEFT JOIN categories c ON c.key = r.category
		WHERE t.receipt_id IS NOT NULL OR t.status = 'ignored'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	l := &Learner{byIBAN: map[string][]int{}, byName: map[string][]int{}}
	for rows.Next() {
		var e example
		var date, name, iban, purpose, status, note string
		if err := rows.Scan(&e.txID, &date, &e.amount, &name, &iban, &purpose, &status, &note,
			&e.category, &e.supplier, &e.desc, &e.net, &e.tax, &e.catLabel, &e.archived); err != nil {
			return nil, err
		}
		e.date, _ = time.Parse("2006-01-02", date)
		e.name, e.iban, e.words = learnName(name), normIBAN(iban), purposeWords(purpose)
		switch {
		case e.category != "":
			e.outcome = "cat:" + e.category
		case status == "ignored":
			e.ignoreTxt = strings.TrimSpace(note)
			e.outcome = "ignore:" + strings.ToLower(e.ignoreTxt)
		default:
			continue
		}
		i := len(l.examples)
		l.examples = append(l.examples, e)
		if e.iban != "" {
			l.byIBAN[e.iban] = append(l.byIBAN[e.iban], i)
		}
		if e.name != "" {
			l.byName[e.name] = append(l.byName[e.name], i)
		}
	}
	return l, rows.Err()
}

// candidates sind frühere Buchungen desselben Empfängers mit gleichem Vorzeichen.
func (l *Learner) candidates(tx *BankTx) []int {
	seen := map[int]bool{}
	var out []int
	add := func(i int) {
		e := l.examples[i]
		if seen[i] || e.txID == tx.ID || (e.amount < 0) != (tx.AmountCents < 0) {
			return
		}
		seen[i] = true
		out = append(out, i)
	}
	if iban := normIBAN(tx.IBAN); iban != "" {
		for _, i := range l.byIBAN[iban] {
			add(i)
		}
	}
	name := learnName(tx.Counterparty)
	if name == "" {
		return out
	}
	for _, i := range l.byName[name] {
		add(i)
	}
	if len(name) >= 5 { // „WEBHOSTER AG“ ↔ „Webhoster AG Berlin“
		for other, idx := range l.byName {
			if other != name && len(other) >= 5 && (strings.Contains(other, name) || strings.Contains(name, other)) {
				for _, i := range idx {
					add(i)
				}
			}
		}
	}
	return out
}

// Suggest bewertet eine Buchung. Ohne passende Beispiele: leerer Vorschlag.
func (l *Learner) Suggest(tx *BankTx) Suggestion {
	cands := l.candidates(tx)
	if len(cands) == 0 {
		return Suggestion{}
	}
	now := time.Now()
	words := purposeWords(tx.Purpose)
	type group struct {
		weight     float64
		count      int
		sameAmount bool
		latest     int
	}
	groups := map[string]*group{}
	var total float64
	for _, i := range cands {
		e := l.examples[i]
		w := 1.0
		switch d := abs64(e.amount - tx.AmountCents); {
		case d == 0:
			w += 2
		case d*5 <= abs64(tx.AmountCents): // bis 20 % Abweichung
			w += 1
		}
		w += 2 * jaccard(words, e.words)
		if !e.date.IsZero() && now.Sub(e.date) > 400*24*time.Hour {
			w *= 0.5
		}
		g := groups[e.outcome]
		if g == nil {
			g = &group{latest: i}
			groups[e.outcome] = g
		}
		g.weight += w
		g.count++
		if e.amount == tx.AmountCents {
			g.sameAmount = true
		}
		if e.date.After(l.examples[g.latest].date) || (e.date.Equal(l.examples[g.latest].date) && e.txID > l.examples[g.latest].txID) {
			g.latest = i
		}
		total += w
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		if groups[keys[a]].weight != groups[keys[b]].weight {
			return groups[keys[a]].weight > groups[keys[b]].weight
		}
		return keys[a] < keys[b]
	})
	best := groups[keys[0]]
	e := l.examples[best.latest]
	sg := Suggestion{Count: best.count, SharePct: int(best.weight/total*100 + 0.5), SameAmount: best.sameAmount}
	if strings.HasPrefix(keys[0], "ignore:") {
		sg.Action, sg.Note = "ignore", e.ignoreTxt
		return sg // Ignorieren wird nur vorgeschlagen, nie automatisch ausgeführt
	}
	if e.archived {
		return Suggestion{}
	}
	sg.Action, sg.Category, sg.CategoryLabel = "receipt", e.category, e.catLabel
	sg.Supplier, sg.Description = e.supplier, e.desc
	if e.net != 0 && e.tax != 0 {
		sg.RateBP = snapRate(money.RoundDiv(e.tax*10000, e.net))
	}
	sg.Confident = sg.SharePct >= 85 && (best.count >= 3 || (best.count >= 2 && best.sameAmount))
	return sg
}

func snapRate(bp int64) int64 {
	for _, r := range []int64{0, 700, 1900} {
		if abs64(bp-r) <= 50 {
			return r
		}
	}
	return bp
}

var legalForms = map[string]bool{"gmbh": true, "mbh": true, "ag": true, "se": true, "kg": true, "ug": true, "co": true, "ohg": true,
	"gbr": true, "ev": true, "e": true, "v": true, "haftungsbeschraenkt": true, "inc": true, "ltd": true, "llc": true, "sa": true,
	"sarl": true, "bv": true, "nv": true, "und": true, "the": true}

// learnName normalisiert einen Empfängernamen: Kleinbuchstaben, ohne
// Rechtsform und Satzzeichen („WEBHOSTER AG“ → „webhoster“).
func learnName(s string) string {
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "Ä", "ae", "Ö", "oe", "Ü", "ue", "&", " ").Replace(s)
	var parts []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if !legalForms[w] {
			parts = append(parts, w)
		}
	}
	return strings.Join(parts, " ")
}

func normIBAN(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	if len(s) < 15 {
		return ""
	}
	return s
}

// purposeWords: aussagekräftige Wörter des Verwendungszwecks (ohne Zahlen und Kurzwörter).
func purposeWords(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) >= 4 {
			m[w] = true
		}
	}
	return m
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return float64(n) / float64(len(a)+len(b)-n)
}

// SupplierCategory schlägt für einen Lieferanten (ohne Bankbuchung, z. B. beim
// Hochladen) die bisher häufigste Kategorie vor.
func (s *Store) SupplierCategory(supplier, kind string) string {
	name := learnName(supplier)
	if name == "" {
		return ""
	}
	rows, err := s.db.Query(`SELECT r.supplier, r.category FROM receipts r JOIN categories c ON c.key = r.category AND c.archived = 0
		WHERE r.kind = ? ORDER BY r.id DESC LIMIT 5000`, kind)
	if err != nil {
		return ""
	}
	defer rows.Close()
	count := map[string]int{}
	best := ""
	for rows.Next() {
		var sup, cat string
		rows.Scan(&sup, &cat)
		if n := learnName(sup); n == name || (len(n) >= 5 && len(name) >= 5 && (strings.Contains(n, name) || strings.Contains(name, n))) {
			count[cat]++
			if best == "" || count[cat] > count[best] {
				best = cat
			}
		}
	}
	return best
}
