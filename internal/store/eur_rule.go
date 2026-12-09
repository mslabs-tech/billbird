package store

import (
	"errors"
	"sort"
	"time"
)

// 10-Tage-Regel (§ 11 Abs. 1 Satz 2 und Abs. 2 Satz 2 EStG): Regelmäßig
// wiederkehrende Einnahmen und Ausgaben, die innerhalb von zehn Tagen vor oder
// nach dem Jahreswechsel fällig und gezahlt werden, gehören in das Jahr, zu dem
// sie wirtschaftlich gehören. Ob das zutrifft, entscheidet der Nutzer; das
// Programm erlaubt die Zuordnung nur, wenn das Zahlungsdatum im Fenster liegt.

// TenDayWindow meldet, ob ein Zahlungsdatum im Fenster 22.12.–10.01. liegt, und
// das Jahr, dem es nach der Regel zugeordnet werden könnte.
func TenDayWindow(paid string) (otherYear string, ok bool) {
	t, err := time.Parse("2006-01-02", paid)
	if err != nil {
		return "", false
	}
	switch {
	case t.Month() == time.December && t.Day() >= 22:
		return itoa(t.Year() + 1), true
	case t.Month() == time.January && t.Day() <= 10:
		return itoa(t.Year() - 1), true
	}
	return "", false
}

// CheckEURYear prüft eine abweichende Jahreszuordnung.
func CheckEURYear(paid, eurYear string) error {
	if eurYear == "" {
		return nil
	}
	if len(paid) < 10 {
		return ValidationError{"ein abweichendes EÜR-Jahr ist nur bei bezahlten Belegen möglich"}
	}
	if eurYear == paid[:4] {
		return nil
	}
	if other, ok := TenDayWindow(paid); ok && other == eurYear {
		return nil
	}
	return ValidationError{"ein abweichendes EÜR-Jahr ist nur für Zahlungen vom 22.12. bis 10.01. möglich (10-Tage-Regel) – und nur für das angrenzende Jahr"}
}

// effectiveYear: Jahr, in dem eine Zahlung in der EÜR zählt.
func effectiveYear(paid, eurYear string) string {
	if eurYear != "" {
		return eurYear
	}
	if len(paid) >= 4 {
		return paid[:4]
	}
	return ""
}

var errNotFinal = errors.New("nur für festgeschriebene, bezahlte Rechnungen möglich")

// SetInvoiceEURYear ordnet eine bezahlte Rechnung nach der 10-Tage-Regel einem Jahr zu.
func (s *Store) SetInvoiceEURYear(id int64, year string) error {
	inv, err := s.Invoice(id)
	if err != nil {
		return err
	}
	if inv.IsDraft() || inv.PaidAt == "" {
		return ValidationError{errNotFinal.Error()}
	}
	if err := CheckEURYear(inv.PaidAt, year); err != nil {
		return err
	}
	if year == inv.PaidAt[:4] {
		year = ""
	}
	_, err = s.db.Exec("UPDATE invoices SET eur_year = ? WHERE id = ?", year, id)
	return err
}

// tenDayCases sucht regelmäßige Zahlungen in den Fenstern am Anfang und Ende des
// Jahres, die dieses Jahr betreffen (zählen dort oder könnten dorthin gehören).
// Regelmäßig: USt-Zahlungen/-Erstattungen, Rechnungen aus Vorlagen sowie
// Lieferanten/Kunden mit Zahlungen in mindestens drei verschiedenen Monaten.
func (s *Store) tenDayCases(year string, receipts []Receipt, cats map[string]Category) ([]TenDayCase, error) {
	months := map[string]map[string]bool{} // Name → Monate mit Zahlung
	mark := func(name, paid string) {
		if name == "" || len(paid) < 7 {
			return
		}
		if months[name] == nil {
			months[name] = map[string]bool{}
		}
		months[name][paid[:7]] = true
	}
	for _, r := range receipts {
		mark("r:"+learnName(r.Supplier), r.PaidAt)
	}
	type inv struct {
		id                       int64
		number, name, paid, eurY string
		amount                   int64
		recurring                bool
	}
	var invs []inv
	// Betrag: die Zahlungen am Tag der vollständigen Zahlung – nur für sie gilt ein abweichendes EÜR-Jahr
	// (paymentsInYear). Ohne Zahlung an diesem Tag (Forderungsausfall, Skonto-Abzug, 0-€-Rechnung) ist
	// dort nichts geflossen, also auch nichts zuzuordnen.
	rows, err := s.db.Query(`SELECT * FROM (SELECT i.id, i.number, i.cust_name, i.paid_at, i.eur_year,
		COALESCE((SELECT SUM(p.amount_cents) FROM invoice_payments p WHERE p.invoice_id = i.id AND p.paid_on = substr(i.paid_at,1,10)), 0) AS amount,
		i.recurring_id IS NOT NULL FROM invoices i
		WHERE i.finalized_at IS NOT NULL AND i.paid_at IS NOT NULL AND i.kind = 'invoice') WHERE amount <> 0`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var i inv
		if err := rows.Scan(&i.id, &i.number, &i.name, &i.paid, &i.eurY, &i.amount, &i.recurring); err != nil {
			rows.Close()
			return nil, err
		}
		i.paid = i.paid[:10]
		mark("i:"+learnName(i.name), i.paid)
		invs = append(invs, i)
	}
	rows.Close()
	regular := func(key string) bool { return len(months[key]) >= 3 }
	relevant := func(paid, eurYear string) (TenDayCase, bool) {
		other, ok := TenDayWindow(paid)
		if !ok {
			return TenDayCase{}, false
		}
		cur := effectiveYear(paid, eurYear)
		if cur != year && other != year && paid[:4] != year {
			return TenDayCase{}, false
		}
		alt := other
		if eurYear != "" {
			alt = paid[:4]
		}
		return TenDayCase{PaidAt: paid, Year: cur, Other: alt, Assigned: eurYear != ""}, true
	}
	var out []TenDayCase
	for _, r := range receipts {
		if r.PaidAt == "" {
			continue
		}
		c, ok := relevant(r.PaidAt, r.EURYear)
		if !ok {
			continue
		}
		pos := cats[r.Category].PosKey
		if pos != "ust_zahlung" && pos != "ust_erstattung" && !regular("r:"+learnName(r.Supplier)) {
			continue
		}
		c.Kind, c.ID, c.Label, c.Cents = "receipt", r.ID, r.Number+" "+r.Supplier, r.GrossCents
		out = append(out, c)
	}
	for _, i := range invs {
		c, ok := relevant(i.paid, i.eurY)
		if !ok || !(i.recurring || regular("i:"+learnName(i.name))) {
			continue
		}
		c.Kind, c.ID, c.Label, c.Cents = "invoice", i.id, i.number+" "+i.name, i.amount
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].PaidAt < out[b].PaidAt })
	return out, nil
}
