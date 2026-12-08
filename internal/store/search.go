package store

import (
	"strings"

	"billbird/internal/money"
)

// likeArg macht aus einem Suchbegriff ein LIKE-Muster „enthält“; %, _ und \ werden wörtlich gesucht
// (in der Abfrage immer mit ESCAPE '\' verwenden).
func likeArg(q string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.TrimSpace(q)) + "%"
}

// searchAmount erkennt einen Suchbegriff mit Dezimalkomma als Betrag („319,00“, „1.234,56“, „-6,38 €“).
// Das Vorzeichen zählt nicht (Storno, Abbuchung werden mitgefunden). Reine Ganzzahlen wie „2026“ oder
// „42“ zählen nicht, sie sind meist Nummern.
func searchAmount(q string) (int64, bool) {
	q = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(q), "€"))
	if !strings.Contains(q, ",") {
		return 0, false
	}
	cents, err := money.Parse(q, 2)
	if cents < 0 {
		cents = -cents
	}
	if err != nil || cents == 0 {
		return 0, false
	}
	return cents, true
}

// textMatch baut eine Bedingung „eine der Spalten enthält q“ (und optional „Betrag passt“) mit Argumenten.
func textMatch(q string, amountCol string, cols ...string) (string, []any) {
	like := likeArg(q)
	parts := make([]string, 0, len(cols)+1)
	args := make([]any, 0, len(cols)+2)
	for _, c := range cols {
		parts = append(parts, c+` LIKE ? ESCAPE '\'`)
		args = append(args, like)
	}
	if amountCol != "" {
		if cents, ok := searchAmount(q); ok {
			parts = append(parts, amountCol+" IN (?, ?)")
			args = append(args, cents, -cents)
		}
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// SearchLimit ist die Zahl der Treffer je Bereich in der Schnellsuche.
const SearchLimit = 10

// SearchResult sind die Treffer der Schnellsuche, je Bereich höchstens SearchLimit;
// More nennt die Bereiche, in denen es weitere Treffer gibt.
type SearchResult struct {
	Customers    []Customer
	Suppliers    []Supplier
	Invoices     []Invoice
	Quotes       []Quote
	Receipts     []Receipt
	Transactions []BankTx
	Articles     []Article
	Projects     []Project
	More         map[string]bool
}

// Total zählt alle gezeigten Treffer.
func (r *SearchResult) Total() int {
	return len(r.Customers) + len(r.Suppliers) + len(r.Invoices) + len(r.Quotes) + len(r.Receipts) + len(r.Transactions) + len(r.Articles) + len(r.Projects)
}

// Search sucht q in Kunden und Lieferanten (auch archivierte), Rechnungen und Entwürfen, Angeboten, Belegen, Bankumsätzen,
// Artikeln und Projekten (alle Status, auch über Aufgaben). Ein Betrag mit Komma findet Rechnungen, Angebote, Belege und Buchungen mit diesem Betrag.
func (s *Store) Search(q string) (*SearchResult, error) {
	q = strings.TrimSpace(q)
	r := &SearchResult{More: map[string]bool{}}
	if q == "" {
		return r, nil
	}
	n := SearchLimit + 1 // ein Treffer mehr zeigt, dass es weitere gibt
	cut := func(key string, l int) int {
		if l > SearchLimit {
			r.More[key] = true
			return SearchLimit
		}
		return l
	}
	var err error
	if r.Customers, err = s.searchCustomers(q, n); err != nil {
		return nil, err
	}
	r.Customers = r.Customers[:cut("customers", len(r.Customers))]
	if r.Suppliers, err = s.Suppliers(true, q, n); err != nil {
		return nil, err
	}
	r.Suppliers = r.Suppliers[:cut("suppliers", len(r.Suppliers))]
	if r.Invoices, err = s.Invoices(InvoiceFilter{Q: q, Limit: n}); err != nil {
		return nil, err
	}
	r.Invoices = r.Invoices[:cut("invoices", len(r.Invoices))]
	if r.Quotes, err = s.Quotes(QuoteFilter{Q: q, Limit: n}); err != nil {
		return nil, err
	}
	r.Quotes = r.Quotes[:cut("quotes", len(r.Quotes))]
	if r.Receipts, err = s.Receipts(ReceiptFilter{Q: q, Limit: n}); err != nil {
		return nil, err
	}
	r.Receipts = r.Receipts[:cut("receipts", len(r.Receipts))]
	if r.Transactions, err = s.FindTransactions(TxFilter{Q: q, Limit: n}); err != nil {
		return nil, err
	}
	r.Transactions = r.Transactions[:cut("transactions", len(r.Transactions))]
	arts, err := s.Articles(true, q)
	if err != nil {
		return nil, err
	}
	r.Articles = arts[:cut("articles", len(arts))]
	if r.Projects, err = s.Projects(ProjectFilter{Status: "all", Q: q, Limit: n}); err != nil {
		return nil, err
	}
	r.Projects = r.Projects[:cut("projects", len(r.Projects))]
	return r, nil
}

func (s *Store) searchCustomers(q string, limit int) ([]Customer, error) {
	cond, args := textMatch(q, "", "name", "number", "contact", "email", "city", "vat_id", "COALESCE(external_ref,'')")
	pc, pa := personMatch("customer", "customers.id", q)
	cond, args = "("+cond+" OR "+pc+")", append(args, pa...)
	rows, err := s.db.Query("SELECT "+customerCols+" FROM customers WHERE "+cond+" ORDER BY archived, name COLLATE NOCASE LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Customer
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}
