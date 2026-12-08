package store

import (
	"database/sql"
	"fmt"
	"strconv"

	"billbird/internal/gobd"
)

// Datenexport für die Betriebsprüfung (Datenträgerüberlassung) eines Kalenderjahres. Enthalten sind:
//   - Rechnungen (festgeschrieben, auch Stornorechnungen) mit Rechnungsdatum im Jahr oder einer Zahlung bzw.
//     einem Abzug im Jahr, dazu ihre Positionen;
//   - Zahlungen und Abzüge (Skonto, Forderungsausfall) mit Datum im Jahr;
//   - Belege mit Belegdatum, Zahlungsdatum oder abweichendem EÜR-Jahr im Jahr;
//   - Bankumsätze mit Buchungsdatum im Jahr;
//   - Stammdaten: alle Kunden, Lieferanten und Kategorien.
// Entwürfe fehlen bewusst (noch kein Beleg). Dokumente (PDF, E-Rechnung, Belegdateien) sind nicht Teil der
// Tabellen; sie liegen in der Datensicherung bzw. werden auf Anforderung einzeln übergeben.

var (
	invoiceKindLabel = map[string]string{"invoice": "Rechnung", "cancellation": "Stornorechnung"}
	invStatusLabel   = map[string]string{"open": "offen", "paid": "erledigt", "cancelled": "storniert"}
	deductionLabel   = map[string]string{"skonto": "Skonto", "bad_debt": "Forderungsausfall"}
	receiptKindLabel = map[string]string{"expense": "Ausgabe", "income": "Einnahme"}
	bankStatusLabel  = map[string]string{"new": "offen", "matched": "zugeordnet", "ignored": "ignoriert", "outgoing": "Ausgang"}
)

func jaNein(b bool) string {
	if b {
		return "ja"
	}
	return "nein"
}

func label(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return k
}

// GoBDExport stellt die Tabellen für den Export des Jahres year (JJJJ) zusammen.
func (s *Store) GoBDExport(year string) (*gobd.DataSet, error) {
	if _, err := strconv.Atoi(year); err != nil || len(year) != 4 {
		return nil, invalidf("Jahr ungültig")
	}
	st, err := s.Settings()
	if err != nil {
		return nil, err
	}
	ds := &gobd.DataSet{Supplier: st.CompanyName, Location: st.City, From: year + "-01-01", To: year + "-12-31",
		Comment: fmt.Sprintf("Datenträgerüberlassung für das Jahr %s, erstellt am %s mit Billbird", year, gobd.Day(Today()))}
	err = s.withTx(func(tx *sql.Tx) error { // eine Transaktion: alle Tabellen aus demselben Stand
		for _, f := range []func(*sql.Tx, string) (gobd.Table, error){
			gobdInvoices, gobdItems, gobdPayments, gobdDeductions, gobdReceipts, gobdBank, gobdCustomers, gobdSuppliers, gobdCategories,
		} {
			t, err := f(tx, year)
			if err != nil {
				return err
			}
			ds.Tables = append(ds.Tables, t)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ds, ds.Validate()
}

// gobdInvoiceSet: Rechnungen des Exports (siehe oben), als Unterabfrage.
const gobdInvoiceSet = `SELECT id FROM invoices WHERE finalized_at IS NOT NULL AND kind IN ('invoice','cancellation') AND (
	substr(issue_date,1,4) = ?1
	OR id IN (SELECT invoice_id FROM invoice_payments WHERE substr(paid_on,1,4) = ?1)
	OR id IN (SELECT invoice_id FROM invoice_deductions WHERE substr(on_date,1,4) = ?1))`

// rows liest alle Zeilen einer Abfrage; conv formatiert die gescannten Werte.
func gobdRows(tx *sql.Tx, n int, q string, args []any, conv func(v []any) []string) ([][]string, error) {
	rs, err := tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out [][]string
	for rs.Next() {
		v := make([]any, n)
		p := make([]any, n)
		for i := range v {
			p[i] = &v[i]
		}
		if err := rs.Scan(p...); err != nil {
			return nil, err
		}
		out = append(out, conv(v))
	}
	return out, rs.Err()
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return fmt.Sprint(v)
}

func num(v any) int64 {
	if x, ok := v.(int64); ok {
		return x
	}
	return 0
}

var (
	colID     = func(name string) gobd.Column { return gobd.Column{Name: name, Kind: gobd.Numeric} }
	colText   = func(name string) gobd.Column { return gobd.Column{Name: name} }
	colDate   = func(name string) gobd.Column { return gobd.Column{Name: name, Kind: gobd.Date} }
	colAmount = func(name string) gobd.Column { return gobd.Column{Name: name, Kind: gobd.Numeric, Accuracy: 2} }
)

func gobdInvoices(tx *sql.Tx, year string) (gobd.Table, error) {
	t := gobd.Table{File: "rechnungen.csv", Name: "Rechnungen", Key: true,
		Description: "Ausgangsrechnungen und Stornorechnungen (festgeschrieben); Beträge in Euro",
		Columns: []gobd.Column{colID("Rechnungs-ID"), colText("Rechnungsnummer"), colText("Art"), colText("Status"),
			colDate("Rechnungsdatum"), colDate("Leistung von"), colDate("Leistung bis"), colDate("Fällig am"),
			colText("Kundennummer"), colText("Kunde"), colText("Land"), colText("USt-IdNr. Kunde"), colText("Kleinunternehmer"),
			colText("Preise brutto"), colAmount("Netto"), colAmount("Umsatzsteuer"), colAmount("Brutto"), colText("Währung"),
			colText("Storno zu Rechnung"), colDate("Erledigt am"), colText("Kategorie"), colText("Steuerbefreiung"), colDate("Festgeschrieben am")}}
	var err error
	t.Rows, err = gobdRows(tx, 23, `SELECT i.id, i.number, i.kind, i.status, i.issue_date, i.service_from, i.service_to, i.due_date,
		i.cust_number, i.cust_name, i.cust_country, i.cust_vat_id, i.small_business, i.prices_gross, i.net_cents, i.tax_cents, i.gross_cents,
		i.currency, COALESCE(c.number,''), COALESCE(i.paid_at,''), i.category, i.tax_exempt_note, i.finalized_at
		FROM invoices i LEFT JOIN invoices c ON c.id = i.cancels_id WHERE i.id IN (`+gobdInvoiceSet+`) ORDER BY i.number`, []any{year},
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), label(invoiceKindLabel, str(v[2])), label(invStatusLabel, str(v[3])),
				gobd.Day(str(v[4])), gobd.Day(str(v[5])), gobd.Day(str(v[6])), gobd.Day(str(v[7])),
				str(v[8]), str(v[9]), str(v[10]), str(v[11]), jaNein(num(v[12]) != 0), jaNein(num(v[13]) != 0),
				gobd.Cents(num(v[14])), gobd.Cents(num(v[15])), gobd.Cents(num(v[16])), str(v[17]), str(v[18]), gobd.Day(str(v[19])),
				str(v[20]), str(v[21]), gobd.Day(str(v[22]))}
		})
	return t, err
}

func gobdItems(tx *sql.Tx, year string) (gobd.Table, error) {
	t := gobd.Table{File: "rechnungspositionen.csv", Name: "Rechnungspositionen",
		Description: "Positionen der Rechnungen; Einzelpreis netto oder brutto wie in der Rechnung angegeben",
		Columns: []gobd.Column{colID("Rechnungs-ID"), colID("Position"), colText("Beschreibung"),
			{Name: "Menge", Kind: gobd.Numeric, Accuracy: 3}, colText("Einheit"), colAmount("Einzelpreis"),
			{Name: "Steuersatz %", Kind: gobd.Numeric, Accuracy: 2}, {Name: "Rabatt %", Kind: gobd.Numeric, Accuracy: 2}, colAmount("Netto")},
		ForeignKeys: []gobd.ForeignKey{{Column: "Rechnungs-ID", References: "Rechnungen"}}}
	var err error
	t.Rows, err = gobdRows(tx, 9, `SELECT invoice_id, pos, description, quantity_milli, unit, unit_price_cents, tax_rate_bp, discount_bp, net_cents
		FROM invoice_items WHERE invoice_id IN (`+gobdInvoiceSet+`) ORDER BY invoice_id, pos`, []any{year},
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), str(v[2]), gobd.Fixed(num(v[3]), 3), str(v[4]), gobd.Cents(num(v[5])),
				gobd.Fixed(num(v[6]), 2), gobd.Fixed(num(v[7]), 2), gobd.Cents(num(v[8]))}
		})
	return t, err
}

func gobdPayments(tx *sql.Tx, year string) (gobd.Table, error) {
	t := gobd.Table{File: "zahlungen.csv", Name: "Zahlungen", Key: true,
		Description: "Zahlungseingänge zu Rechnungen (Erstattungen zu Stornorechnungen negativ), anteilig in Netto und Umsatzsteuer",
		Columns: []gobd.Column{colID("Zahlungs-ID"), colID("Rechnungs-ID"), colDate("Datum"), colAmount("Betrag"), colAmount("Netto"),
			colAmount("Umsatzsteuer"), colText("Quelle"), colText("Bankumsatz-ID"), colText("Notiz")},
		ForeignKeys: []gobd.ForeignKey{{Column: "Rechnungs-ID", References: "Rechnungen"}}}
	var err error
	t.Rows, err = gobdRows(tx, 9, `SELECT id, invoice_id, paid_on, amount_cents, net_cents, tax_cents, source, COALESCE(bank_tx_id,''), note
		FROM invoice_payments WHERE substr(paid_on,1,4) = ? ORDER BY paid_on, id`, []any{year},
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), gobd.Day(str(v[2])), gobd.Cents(num(v[3])), gobd.Cents(num(v[4])), gobd.Cents(num(v[5])),
				str(v[6]), str(v[7]), str(v[8])}
		})
	return t, err
}

func gobdDeductions(tx *sql.Tx, year string) (gobd.Table, error) {
	t := gobd.Table{File: "abzuege.csv", Name: "Abzuege", Key: true,
		Description: "Skonto und Forderungsausfall: schließen eine Rechnung ohne Zahlung; Minderung von Entgelt und Umsatzsteuer (§ 17 UStG), keine Einnahme",
		Columns: []gobd.Column{colID("Abzugs-ID"), colID("Rechnungs-ID"), colText("Art"), colDate("Datum"), colAmount("Betrag"),
			colAmount("Netto"), colAmount("Umsatzsteuer"), colText("Grund")},
		ForeignKeys: []gobd.ForeignKey{{Column: "Rechnungs-ID", References: "Rechnungen"}}}
	var err error
	t.Rows, err = gobdRows(tx, 8, `SELECT id, invoice_id, kind, on_date, amount_cents, net_cents, tax_cents, note
		FROM invoice_deductions WHERE substr(on_date,1,4) = ? ORDER BY on_date, id`, []any{year},
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), label(deductionLabel, str(v[2])), gobd.Day(str(v[3])), gobd.Cents(num(v[4])),
				gobd.Cents(num(v[5])), gobd.Cents(num(v[6])), str(v[7])}
		})
	return t, err
}

func gobdReceipts(tx *sql.Tx, year string) (gobd.Table, error) {
	t := gobd.Table{File: "belege.csv", Name: "Belege", Key: true,
		Description: "Ausgaben und sonstige Einnahmen mit Belegdatum, Zahlungsdatum oder EÜR-Jahr im Zeitraum; Beträge in Euro",
		Columns: []gobd.Column{colID("Beleg-ID"), colText("Belegnummer"), colText("Art"), colDate("Belegdatum"), colText("Lieferant"),
			colText("USt-IdNr. Lieferant"), colText("Rechnungsnummer Lieferant"), colText("Beschreibung"), colText("Kategorie"),
			colAmount("Netto"), colAmount("Vorsteuer"), colAmount("Brutto"), colDate("Fällig am"), colDate("Bezahlt am"), colText("EÜR-Jahr"),
			colText("Zahlungsart"), colText("Quelle"), colText("AfA-Methode"), colID("Nutzungsdauer Jahre"), colDate("Anschaffung"),
			colDate("Abgang"), colText("Notizen")}}
	var err error
	t.Rows, err = gobdRows(tx, 22, `SELECT id, number, kind, receipt_date, supplier, supplier_vat_id, external_no, description, category,
		net_cents, tax_cents, gross_cents, due_date, paid_at, eur_year, payment_method, source, asset_method, asset_life_years, acquired_on,
		disposed_on, notes FROM receipts
		WHERE substr(receipt_date,1,4) = ?1 OR substr(paid_at,1,4) = ?1 OR eur_year = ?1 ORDER BY receipt_date, id`, []any{year},
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), label(receiptKindLabel, str(v[2])), gobd.Day(str(v[3])), str(v[4]), str(v[5]), str(v[6]),
				str(v[7]), str(v[8]), gobd.Cents(num(v[9])), gobd.Cents(num(v[10])), gobd.Cents(num(v[11])), gobd.Day(str(v[12])),
				gobd.Day(str(v[13])), str(v[14]), str(v[15]), str(v[16]), str(v[17]), str(v[18]), gobd.Day(str(v[19])), gobd.Day(str(v[20])),
				str(v[21])}
		})
	return t, err
}

func gobdBank(tx *sql.Tx, year string) (gobd.Table, error) {
	t := gobd.Table{File: "bankumsaetze.csv", Name: "Bankumsaetze", Key: true,
		Description: "Kontoumsätze mit Buchungsdatum im Zeitraum (Eingänge positiv, Ausgänge negativ) und Zuordnung",
		Columns: []gobd.Column{colID("Bankumsatz-ID"), colDate("Buchungsdatum"), colDate("Wertstellung"), colAmount("Betrag"), colText("Währung"),
			colText("Gegenseite"), colText("IBAN Gegenseite"), colText("Verwendungszweck"), colText("Status"), colText("Rechnungsnummer"),
			colText("Belegnummer"), colText("Notiz")}}
	var err error
	t.Rows, err = gobdRows(tx, 12, `SELECT t.id, t.booking_date, t.value_date, t.amount_cents, t.currency, t.counterparty, t.counterparty_iban,
		t.purpose, t.status, COALESCE(i.number,''), COALESCE(r.number,''), t.note
		FROM bank_transactions t LEFT JOIN invoices i ON i.id = t.invoice_id LEFT JOIN receipts r ON r.id = t.receipt_id
		WHERE substr(t.booking_date,1,4) = ? ORDER BY t.booking_date, t.id`, []any{year},
		func(v []any) []string {
			return []string{str(v[0]), gobd.Day(str(v[1])), gobd.Day(str(v[2])), gobd.Cents(num(v[3])), str(v[4]), str(v[5]), str(v[6]),
				str(v[7]), label(bankStatusLabel, str(v[8])), str(v[9]), str(v[10]), str(v[11])}
		})
	return t, err
}

func gobdCustomers(tx *sql.Tx, _ string) (gobd.Table, error) {
	t := gobd.Table{File: "kunden.csv", Name: "Kunden", Key: true, Description: "Kundenstammdaten (aktueller Stand)",
		Columns: []gobd.Column{colText("Kundennummer"), colText("Name"), colText("Ansprechpartner"), colText("Straße"), colText("PLZ"),
			colText("Ort"), colText("Land"), colText("E-Mail"), colText("USt-IdNr."), colText("Leitweg-ID"), colText("Archiviert")}}
	var err error
	t.Rows, err = gobdRows(tx, 11, `SELECT number, name, contact, street, zip, city, country, email, vat_id, buyer_ref, archived
		FROM customers ORDER BY number`, nil,
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), str(v[2]), str(v[3]), str(v[4]), str(v[5]), str(v[6]), str(v[7]), str(v[8]), str(v[9]),
				jaNein(num(v[10]) != 0)}
		})
	return t, err
}

func gobdSuppliers(tx *sql.Tx, _ string) (gobd.Table, error) {
	t := gobd.Table{File: "lieferanten.csv", Name: "Lieferanten", Key: true, Description: "Lieferantenstammdaten (aktueller Stand)",
		Columns: []gobd.Column{colText("Lieferantennummer"), colText("Name"), colText("Ansprechpartner"), colText("Straße"), colText("PLZ"),
			colText("Ort"), colText("Land"), colText("E-Mail"), colText("Telefon"), colText("USt-IdNr."), colText("IBAN"), colText("Archiviert")}}
	var err error
	t.Rows, err = gobdRows(tx, 12, `SELECT number, name, contact, street, zip, city, country, email, phone, vat_id, iban, archived
		FROM suppliers ORDER BY number`, nil,
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), str(v[2]), str(v[3]), str(v[4]), str(v[5]), str(v[6]), str(v[7]), str(v[8]), str(v[9]),
				str(v[10]), jaNein(num(v[11]) != 0)}
		})
	return t, err
}

func gobdCategories(tx *sql.Tx, _ string) (gobd.Table, error) {
	t := gobd.Table{File: "kategorien.csv", Name: "Kategorien", Key: true,
		Description: "Kategorien der Rechnungen und Belege mit ihrer Position in der Einnahmenüberschussrechnung",
		Columns:     []gobd.Column{colText("Schlüssel"), colText("Bezeichnung"), colText("Art"), colText("EÜR-Position"), colText("Archiviert")}}
	var err error
	t.Rows, err = gobdRows(tx, 5, `SELECT key, label, kind, position, archived FROM categories ORDER BY kind, key`, nil,
		func(v []any) []string {
			return []string{str(v[0]), str(v[1]), label(receiptKindLabel, str(v[2])),
				positionLabel(str(v[3])), jaNein(num(v[4]) != 0)}
		})
	return t, err
}

// positionLabel benennt eine EÜR-Position (Schlüssel, falls unbekannt).
func positionLabel(key string) string {
	for _, p := range Positions {
		if p.Key == key {
			return p.Label
		}
	}
	return key
}

// DataYears sind die Jahre mit Rechnungen, Belegen oder Bankumsätzen bis zum laufenden Jahr, neueste zuerst.
func (s *Store) DataYears() ([]string, error) {
	var first sql.NullString
	err := s.db.QueryRow(`SELECT MIN(y) FROM (
		SELECT MIN(substr(issue_date,1,4)) AS y FROM invoices WHERE finalized_at IS NOT NULL AND issue_date <> ''
		UNION ALL SELECT MIN(substr(receipt_date,1,4)) FROM receipts
		UNION ALL SELECT MIN(substr(booking_date,1,4)) FROM bank_transactions)`).Scan(&first)
	if err != nil {
		return nil, err
	}
	cur, _ := strconv.Atoi(Today()[:4])
	from := cur
	if y, err := strconv.Atoi(first.String); err == nil && y < cur && y > cur-30 {
		from = y
	}
	var out []string
	for y := cur; y >= from; y-- {
		out = append(out, strconv.Itoa(y))
	}
	return out, nil
}
