package store

import (
	"sort"

	"billbird/internal/money"
)

// EURLine ist eine Zeile der Einnahmenüberschussrechnung. Für das Finanzamt
// zählen die Positionen; Details enthält dieselben Beträge je eigener Kategorie.
type EURLine struct {
	Key     string
	Label   string
	Cents   int64
	Count   int
	Note    string
	Details []EURLine
}

// EUR fasst ein Jahr nach dem Zufluss-/Abflussprinzip (§ 11 EStG) zusammen:
// maßgeblich ist das Zahlungsdatum, nicht das Rechnungsdatum.
type EUR struct {
	Year          string
	SmallBusiness bool

	Income      []EURLine
	IncomeTotal int64

	Expenses     []EURLine
	ExpenseTotal int64

	Profit int64

	AssetsMissing  []Asset   // Anlagegüter, für die noch keine AfA gerechnet werden kann
	AssetNotes     []string  // Hinweise zu GWG und Sammelposten
	AssetCount     int       // Anlagegüter mit AfA oder Abgang im Jahr
	NotDeductible  int64     // z. B. 30 % Bewirtung
	UnpaidReceipts []Receipt // Belege des Jahres ohne Zahlungsdatum
	OpenBankTx     int       // nicht zugeordnete Buchungen im Jahr
	UnpaidInvoices int       // offene Rechnungen mit Datum im Jahr (noch kein Zufluss)
	OpenRefunds    int       // Stornos bezahlter Rechnungen ohne Erstattungsdatum (noch kein Abfluss)
	ModeMismatch   int       // Rechnungen des Jahres mit anderer Kleinunternehmer-Einstellung als smallBusiness
	ReceiptsNoFile int
	InvoiceCount   int
	ReceiptCount   int
	TenDay         []TenDayCase // Zahlungen um den Jahreswechsel, die unter die 10-Tage-Regel fallen könnten
}

// TenDayCase ist eine regelmäßige Zahlung im Fenster 22.12.–10.01.
type TenDayCase struct {
	Kind     string // receipt | invoice
	ID       int64
	Label    string
	PaidAt   string
	Cents    int64
	Year     string // Jahr, in dem sie derzeit zählt
	Other    string // Jahr, dem sie nach der Regel zugeordnet werden könnte
	Assigned bool   // Zuordnung bereits geändert
}

// eurBuilder sammelt Beträge je Position und darin je Kategorie.
type eurBuilder struct {
	pos  map[string]*EURLine
	cats map[string]map[string]*EURLine
}

func newEURBuilder() *eurBuilder {
	return &eurBuilder{pos: map[string]*EURLine{}, cats: map[string]map[string]*EURLine{}}
}

func (b *eurBuilder) add(p Position, catKey, catLabel string, cents int64) {
	l := b.pos[p.Key]
	if l == nil {
		l = &EURLine{Key: p.Key, Label: p.Label}
		if p.DeductiblePct < 100 && !p.Asset {
			l.Note = "nur abziehbarer Anteil"
		}
		b.pos[p.Key] = l
		b.cats[p.Key] = map[string]*EURLine{}
	}
	l.Cents += cents
	l.Count++
	d := b.cats[p.Key][catKey]
	if d == nil {
		d = &EURLine{Key: catKey, Label: catLabel}
		b.cats[p.Key][catKey] = d
	}
	d.Cents += cents
	d.Count++
}

// lines liefert die Positionen in der Reihenfolge der Anlage, Details nach Betrag.
func (b *eurBuilder) lines() []EURLine {
	var out []EURLine
	for _, p := range Positions {
		l := b.pos[p.Key]
		if l == nil {
			continue
		}
		for _, d := range b.cats[p.Key] {
			l.Details = append(l.Details, *d)
		}
		sort.Slice(l.Details, func(i, j int) bool {
			if l.Details[i].Cents != l.Details[j].Cents {
				return abs64(l.Details[i].Cents) > abs64(l.Details[j].Cents)
			}
			return l.Details[i].Label < l.Details[j].Label
		})
		out = append(out, *l)
	}
	return out
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func (s *Store) EUR(year string, smallBusiness bool) (*EUR, error) {
	e := &EUR{Year: year, SmallBusiness: smallBusiness}
	cats, err := s.CategoryMap()
	if err != nil {
		return nil, err
	}
	catOf := func(key string, kind string) (Category, Position) {
		c, ok := cats[key]
		if !ok {
			fallback := "sonstige"
			if kind == "income" {
				fallback = "einnahme_sonstige"
			}
			c = Category{Key: key, Label: key, Kind: kind, PosKey: fallback}
			c.Position, _ = PositionByKey(fallback)
		}
		return c, c.Position
	}
	income, expense := newEURBuilder(), newEURBuilder()

	// Einnahmen aus Rechnungen (Zahlungen inkl. Teilzahlungen und Erstattungen), maßgeblich: Zahlungstag
	pays, err := s.paymentsInYear(year)
	if err != nil {
		return nil, err
	}
	var invTax int64
	revenue, _ := PositionByKey(PosRevenue)
	if smallBusiness {
		revenue.Label = "Betriebseinnahmen (Kleinunternehmer, brutto)"
	} else {
		revenue.Label = "Umsatzsteuerpflichtige Betriebseinnahmen (netto)"
	}
	seen := map[int64]bool{}
	for _, p := range pays {
		c, _ := catOf(p.category, "income")
		if p.category == "" {
			c, _ = catOf(PosRevenue, "income")
		}
		amount := p.NetCents
		if smallBusiness {
			amount = p.AmountCents
		} else {
			invTax += p.TaxCents
		}
		income.add(revenue, c.Key, c.Label, amount)
		seen[p.InvoiceID] = true
	}
	e.InvoiceCount = len(seen)

	receipts, err := s.Receipts(ReceiptFilter{Limit: -1})
	if err != nil {
		return nil, err
	}
	var inputTax, otherIncomeTax int64
	for _, r := range receipts {
		if r.PaidAt == "" {
			if r.Date[:4] == year {
				e.UnpaidReceipts = append(e.UnpaidReceipts, r)
			}
			continue
		}
		if effectiveYear(r.PaidAt, r.EURYear) != year {
			continue
		}
		e.ReceiptCount++
		if r.FileCount == 0 {
			e.ReceiptsNoFile++
		}
		c, p := catOf(r.Category, r.Kind)
		if r.Kind == "income" {
			amount := r.NetCents
			if p.NoInputTax || smallBusiness {
				amount = r.GrossCents
			} else {
				otherIncomeTax += r.TaxCents
			}
			income.add(p, c.Key, c.Label, amount)
			continue
		}
		base := r.NetCents
		if smallBusiness || p.NoInputTax {
			base = r.GrossCents
		} else {
			inputTax += r.TaxCents
		}
		if p.Asset {
			continue // Abschreibung statt Ausgabe, siehe unten
		}
		ded := money.RoundDiv(base*p.DeductiblePct, 100)
		e.NotDeductible += base - ded
		expense.add(p, c.Key, c.Label, ded)
	}
	e.Income = income.lines()
	if len(e.Income) == 0 || e.Income[0].Key != PosRevenue {
		// Erlöszeile immer zeigen, auch ohne bezahlte Rechnungen
		e.Income = append([]EURLine{{Key: PosRevenue, Label: revenue.Label}}, e.Income...)
	}
	if !smallBusiness {
		ust := EURLine{Key: "ust", Label: "Vereinnahmte Umsatzsteuer", Cents: invTax + otherIncomeTax}
		e.Income = append(e.Income[:1], append([]EURLine{ust}, e.Income[1:]...)...)
	}
	e.Expenses = expense.lines()
	if err := s.addDepreciation(e, smallBusiness); err != nil {
		return nil, err
	}
	if !smallBusiness {
		e.Expenses = append(e.Expenses, EURLine{Key: "vorsteuer", Label: "Gezahlte Vorsteuerbeträge", Cents: inputTax})
	}
	for _, l := range e.Income {
		e.IncomeTotal += l.Cents
	}
	for _, l := range e.Expenses {
		e.ExpenseTotal += l.Cents
	}
	e.Profit = e.IncomeTotal - e.ExpenseTotal

	if e.TenDay, err = s.tenDayCases(year, receipts, cats); err != nil {
		return nil, err
	}
	s.db.QueryRow("SELECT COUNT(*) FROM bank_transactions WHERE status = 'new' AND substr(booking_date,1,4) = ?", year).Scan(&e.OpenBankTx)
	s.db.QueryRow("SELECT COUNT(*) FROM invoices WHERE status = 'open' AND kind = 'invoice' AND substr(issue_date,1,4) = ?", year).Scan(&e.UnpaidInvoices)
	// Die EÜR rechnet mit der aktuellen Kleinunternehmer-Einstellung. Wurde im Jahr anders fakturiert, hat sie
	// sich seitdem geändert – dann stimmen Vorsteuer und AfA-Basis nicht (Hinweis statt stiller Abweichung).
	e.ModeMismatch = s.smallBusinessMismatch(year, smallBusiness)
	// offene Erstattungen ab dem Jahr, in dem die stornierte Rechnung bezahlt wurde
	s.db.QueryRow(`SELECT COUNT(*) FROM invoices i JOIN invoices o ON o.id = i.cancels_id
		WHERE i.status = 'open' AND i.kind = 'cancellation'
		AND substr((SELECT MIN(p.paid_on) FROM invoice_payments p WHERE p.invoice_id = o.id),1,4) <= ?`, year).Scan(&e.OpenRefunds)
	return e, nil
}

// smallBusinessMismatch zählt die festgeschriebenen Rechnungen (ohne Stornos) mit Rechnungsdatum im Jahr, die
// mit anderer Kleinunternehmer-Einstellung als smallBusiness gestellt wurden.
func (s *Store) smallBusinessMismatch(year string, smallBusiness bool) int {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM invoices WHERE finalized_at IS NOT NULL AND kind = 'invoice'
		AND substr(issue_date,1,4) = ? AND small_business <> ?`, year, smallBusiness).Scan(&n)
	return n
}

type eurPayment struct {
	Payment
	category string
}

// paymentsInYear liefert die Zahlungen zu Rechnungen, die in der EÜR des Jahres zählen.
// Ein abweichendes EÜR-Jahr (10-Tage-Regel) gilt für die Zahlung am Tag der vollständigen Zahlung.
func (s *Store) paymentsInYear(year string) ([]eurPayment, error) {
	rows, err := s.db.Query(`SELECT p.id, p.invoice_id, p.paid_on, p.amount_cents, p.net_cents, p.tax_cents, i.category
		FROM invoice_payments p JOIN invoices i ON i.id = p.invoice_id
		WHERE i.finalized_at IS NOT NULL AND (CASE WHEN i.eur_year <> '' AND p.paid_on = substr(COALESCE(i.paid_at,''),1,10)
			THEN i.eur_year ELSE substr(p.paid_on,1,4) END) = ?
		ORDER BY p.paid_on, p.id`, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []eurPayment
	for rows.Next() {
		var p eurPayment
		if err := rows.Scan(&p.ID, &p.InvoiceID, &p.PaidOn, &p.AmountCents, &p.NetCents, &p.TaxCents, &p.category); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// addDepreciation ergänzt AfA, Auflösung der Sammelposten und Restbuchwerte
// ausgeschiedener Anlagegüter. Maßgeblich ist die Anschaffung, nicht die Zahlung.
func (s *Store) addDepreciation(e *EUR, smallBusiness bool) error {
	reg, err := s.AssetRegister(e.Year, smallBusiness)
	if err != nil {
		return err
	}
	e.AssetsMissing, e.AssetNotes = reg.Missing, reg.Notes
	afa := EURLine{Key: "afa", Label: "Absetzung für Abnutzung (AfA) auf Anlagegüter"}
	pool := EURLine{Key: "sammelposten", Label: "Auflösung Sammelposten (§ 6 Abs. 2a EStG)"}
	rest := EURLine{Key: "restbuchwert", Label: "Restbuchwert ausgeschiedener Anlagegüter"}
	for _, r := range reg.Rows {
		label := r.Number + " " + firstNonEmptyStr(r.Description, r.Supplier)
		add := func(l *EURLine, cents int64) {
			if cents == 0 {
				return
			}
			l.Cents += cents
			l.Count++
			l.Details = append(l.Details, EURLine{Key: r.Category, Label: label, Cents: cents, Count: 1})
		}
		if r.AssetMethod == AssetPool {
			add(&pool, r.AfA)
		} else {
			add(&afa, r.AfA)
		}
		add(&rest, r.Disposal)
		if r.AfA != 0 || r.Disposal != 0 {
			e.AssetCount++
		}
	}
	for _, l := range []EURLine{afa, pool, rest} {
		if l.Count > 0 {
			e.Expenses = append(e.Expenses, l)
		}
	}
	return nil
}

func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
