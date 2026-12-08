package store

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// Category ist eine selbst angelegte Kategorie für Einnahmen oder Ausgaben
// (z. B. „Webhosting“). Für das Finanzamt zählt die zugeordnete EÜR-Position;
// Auswertungen und die ausführliche EÜR zeigen die Kategorie selbst.
type Category struct {
	Key      string
	Label    string
	Kind     string // income | expense
	PosKey   string
	Archived bool
	Uses     int // Belege und Rechnungen (nur in CategoryList)
	Position     // Steuerliche Eigenschaften der Position (NoInputTax, Asset, …)
}

const categoryCols = "key, label, kind, position, archived"

func (s *Store) scanCategories(q string, args ...any) ([]Category, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.Key, &c.Label, &c.Kind, &c.PosKey, &c.Archived); err != nil {
			return nil, err
		}
		c.Position, _ = PositionByKey(c.PosKey)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Categories liefert die Kategorien einer Art ("" = alle), ohne archivierte.
func (s *Store) Categories(kind string) ([]Category, error) {
	return s.scanCategories("SELECT "+categoryCols+" FROM categories WHERE archived = 0 AND (? = '' OR kind = ?) ORDER BY kind DESC, label COLLATE NOCASE", kind, kind)
}

// CategoryList liefert alle Kategorien mit Anzahl der Verwendungen (für die Einstellungen).
func (s *Store) CategoryList() ([]Category, error) {
	list, err := s.scanCategories("SELECT " + categoryCols + " FROM categories ORDER BY archived, kind DESC, label COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	uses := map[string]int{}
	rows, err := s.db.Query(`SELECT category, COUNT(*) FROM (SELECT category FROM receipts UNION ALL SELECT category FROM invoices WHERE category <> '')
		GROUP BY category`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		rows.Scan(&k, &n)
		uses[k] = n
	}
	for i := range list {
		list[i].Uses = uses[list[i].Key]
	}
	return list, rows.Err()
}

// CategoryMap liefert alle Kategorien (auch archivierte) nach Schlüssel.
func (s *Store) CategoryMap() (map[string]Category, error) {
	list, err := s.scanCategories("SELECT " + categoryCols + " FROM categories")
	if err != nil {
		return nil, err
	}
	m := make(map[string]Category, len(list))
	for _, c := range list {
		m[c.Key] = c
	}
	return m, nil
}

func (s *Store) Category(key string) (Category, bool) {
	if key == "" {
		return Category{}, false
	}
	list, err := s.scanCategories("SELECT "+categoryCols+" FROM categories WHERE key = ?", key)
	if err != nil || len(list) == 0 {
		return Category{}, false
	}
	return list[0], true
}

// CategoryLabel liefert den Namen einer Kategorie (oder den Schlüssel, falls unbekannt).
func (s *Store) CategoryLabel(key string) string {
	if c, ok := s.Category(key); ok {
		return c.Label
	}
	return key
}

// SaveCategory legt eine Kategorie an (Key leer) oder ändert Name und EÜR-Position.
func (s *Store) SaveCategory(c *Category) error {
	c.Label = strings.Join(strings.Fields(c.Label), " ")
	if c.Label == "" {
		return errors.New("Name fehlt")
	}
	if len([]rune(c.Label)) > 60 {
		return errors.New("Name ist zu lang (höchstens 60 Zeichen)")
	}
	pos, ok := PositionByKey(c.PosKey)
	if !ok {
		return errors.New("bitte eine EÜR-Position wählen")
	}
	if c.Key != "" {
		old, ok := s.Category(c.Key)
		if !ok {
			return ErrNotFound
		}
		c.Kind = old.Kind
	}
	if c.Kind != "income" && c.Kind != "expense" {
		return errors.New("Art fehlt")
	}
	if pos.Kind != c.Kind {
		return errors.New("die EÜR-Position passt nicht zur Art (Einnahme/Ausgabe)")
	}
	var dup string
	s.db.QueryRow("SELECT key FROM categories WHERE kind = ? AND lower(label) = lower(?) AND key <> ?", c.Kind, c.Label, c.Key).Scan(&dup)
	if dup != "" {
		return fmt.Errorf("es gibt schon eine Kategorie „%s“", c.Label)
	}
	if c.Key != "" {
		_, err := s.db.Exec("UPDATE categories SET label = ?, position = ?, archived = ? WHERE key = ?", c.Label, c.PosKey, c.Archived, c.Key)
		return err
	}
	base := slug(c.Label)
	for i := 1; ; i++ {
		key := "k_" + base
		if i > 1 {
			key = fmt.Sprintf("k_%s_%d", base, i)
		}
		res, err := s.db.Exec("INSERT OR IGNORE INTO categories(key, label, kind, position, created_at) VALUES(?,?,?,?,?)",
			key, c.Label, c.Kind, c.PosKey, nowTS())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			c.Key = key
			return nil
		}
	}
}

// DeleteCategory löscht eine unbenutzte Kategorie; benutzte werden archiviert.
func (s *Store) DeleteCategory(key string) (archived bool, err error) {
	var n int
	s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM receipts WHERE category = ?) + (SELECT COUNT(*) FROM invoices WHERE category = ?)
		+ (SELECT COUNT(*) FROM expense_rules WHERE category = ?) + (SELECT COUNT(*) FROM rules WHERE category = ?)
		+ (SELECT COUNT(*) FROM recurring WHERE category = ?)`, key, key, key, key, key).Scan(&n)
	if n > 0 {
		_, err = s.db.Exec("UPDATE categories SET archived = 1 WHERE key = ?", key)
		return true, err
	}
	_, err = s.db.Exec("DELETE FROM categories WHERE key = ?", key)
	return false, err
}

// RevenueCategory ist die Standardkategorie für Rechnungen.
func (s *Store) RevenueCategory() string {
	var k string
	if s.db.QueryRow("SELECT key FROM categories WHERE key = ? AND archived = 0", PosRevenue).Scan(&k) == nil {
		return k
	}
	s.db.QueryRow("SELECT key FROM categories WHERE position = ? AND archived = 0 ORDER BY label LIMIT 1", PosRevenue).Scan(&k)
	return k
}

// CustomerCategory schlägt die Kategorie vor, die bei Rechnungen an diesen Kunden
// am häufigsten verwendet wurde (sonst die Standardkategorie).
func (s *Store) CustomerCategory(customerID int64) string {
	var k string
	s.db.QueryRow(`SELECT i.category FROM invoices i JOIN categories c ON c.key = i.category AND c.archived = 0
		WHERE i.customer_id = ? GROUP BY i.category ORDER BY COUNT(*) DESC, MAX(i.id) DESC LIMIT 1`, customerID).Scan(&k)
	if k == "" {
		k = s.RevenueCategory()
	}
	return k
}

// SetInvoiceCategory ändert nur die Einordnung (auch bei festgeschriebenen
// Rechnungen erlaubt: sie ist kein Bestandteil des Belegs).
func (s *Store) SetInvoiceCategory(id int64, key string) error {
	c, ok := s.Category(key)
	if !ok || c.Kind != "income" || c.PosKey != PosRevenue {
		return errors.New("bitte eine Kategorie für Umsatzerlöse wählen")
	}
	_, err := s.db.Exec("UPDATE invoices SET category = ? WHERE id = ?", key, id)
	return err
}

func slug(s string) string {
	r := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "Ä", "ae", "Ö", "oe", "Ü", "ue")
	s = strings.ToLower(r.Replace(s))
	var b strings.Builder
	dash := false
	for _, ch := range s {
		if ch < 128 && (unicode.IsLetter(ch) || unicode.IsDigit(ch)) {
			b.WriteRune(ch)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('_')
			dash = true
		}
		if b.Len() >= 30 {
			break
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "kategorie"
	}
	return out
}
