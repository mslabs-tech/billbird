package store

import (
	"database/sql"
	"errors"
	"strings"

	"billbird/internal/money"
)

// Article ist eine Vorlage für Rechnungs- und Angebotspositionen (Artikelstamm).
type Article struct {
	ID          int64
	Number      string // Artikelnummer, optional, eindeutig
	Name        string // Kurzbezeichnung für Auswahl und Liste
	Description string // Positionstext; leer = Name
	Unit        string
	PriceCents  int64
	PriceGross  bool  // Preis enthält die Umsatzsteuer
	RateBP      int64 // Steuersatz in Basispunkten
	Archived    bool
	CreatedAt   string
	UpdatedAt   string
}

// Text ist der Positionstext beim Einfügen.
func (a *Article) Text() string {
	if strings.TrimSpace(a.Description) != "" {
		return a.Description
	}
	return a.Name
}

// PriceFor liefert den Einzelpreis für ein Dokument mit Netto- (gross = false) oder Bruttopreisen.
// Umgerechnet wird mit dem Steuersatz des Artikels, kaufmännisch auf Cent gerundet; bei Kleinunternehmern
// (small) gibt es keine Umsatzsteuer, der Preis bleibt wie gespeichert.
func (a *Article) PriceFor(gross, small bool) int64 {
	switch {
	case small || gross == a.PriceGross:
		return a.PriceCents
	case gross:
		return money.RoundDiv(a.PriceCents*(10000+a.RateBP), 10000)
	default:
		return money.RoundDiv(a.PriceCents*10000, 10000+a.RateBP)
	}
}

func (a *Article) validate() error {
	a.Number, a.Name, a.Unit = strings.TrimSpace(a.Number), strings.TrimSpace(a.Name), strings.TrimSpace(a.Unit)
	switch {
	case a.Name == "":
		return invalidf("Bezeichnung fehlt.")
	case len(a.Name) > 200 || len(a.Number) > 50 || len(a.Unit) > 30 || len(a.Description) > 5000:
		return invalidf("Bezeichnung, Nummer, Einheit oder Text zu lang.")
	case a.PriceCents < 0 || a.PriceCents > MaxPriceCents:
		return invalidf("Preis außerhalb des zulässigen Bereichs (0 bis 10 Mio. €).")
	case a.RateBP < 0 || a.RateBP > 10000:
		return invalidf("Steuersatz ungültig.")
	}
	return nil
}

const articleCols = "id, COALESCE(number,''), name, description, unit, price_cents, price_gross, tax_rate_bp, archived, created_at, updated_at"

func scanArticle(r scanner) (*Article, error) {
	a := &Article{}
	err := r.Scan(&a.ID, &a.Number, &a.Name, &a.Description, &a.Unit, &a.PriceCents, &a.PriceGross, &a.RateBP, &a.Archived, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

func (s *Store) Article(id int64) (*Article, error) {
	return scanArticle(s.db.QueryRow("SELECT "+articleCols+" FROM articles WHERE id = ?", id))
}

// Articles listet Artikel nach Nummer bzw. Name; q sucht in Nummer, Name und Text.
func (s *Store) Articles(includeArchived bool, q string) ([]Article, error) {
	where := []string{"1=1"}
	var args []any
	if !includeArchived {
		where = append(where, "archived = 0")
	}
	if q = strings.TrimSpace(q); q != "" {
		where = append(where, "(number LIKE ? ESCAPE '\\' OR name LIKE ? ESCAPE '\\' OR description LIKE ? ESCAPE '\\')")
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
		args = append(args, like, like, like)
	}
	rows, err := s.db.Query("SELECT "+articleCols+" FROM articles WHERE "+strings.Join(where, " AND ")+
		" ORDER BY archived, number IS NULL, number, name COLLATE NOCASE", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Article
	for rows.Next() {
		a, err := scanArticle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// SaveArticle legt einen Artikel an (ID 0) oder ändert ihn.
func (s *Store) SaveArticle(a *Article) error {
	if err := a.validate(); err != nil {
		return err
	}
	if a.Number != "" {
		var other int64
		err := s.db.QueryRow("SELECT id FROM articles WHERE number = ? AND id <> ?", a.Number, a.ID).Scan(&other)
		if err == nil {
			return invalidf("Die Artikelnummer %s ist schon vergeben.", a.Number)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	now := nowTS()
	if a.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO articles(number, name, description, unit, price_cents, price_gross, tax_rate_bp, archived, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, nullStr(a.Number), a.Name, a.Description, a.Unit, a.PriceCents, a.PriceGross, a.RateBP, a.Archived, now, now)
		if err != nil {
			return err
		}
		a.ID, err = res.LastInsertId()
		a.CreatedAt, a.UpdatedAt = now, now
		return err
	}
	res, err := s.db.Exec(`UPDATE articles SET number=?, name=?, description=?, unit=?, price_cents=?, price_gross=?, tax_rate_bp=?, archived=?, updated_at=?
		WHERE id=?`, nullStr(a.Number), a.Name, a.Description, a.Unit, a.PriceCents, a.PriceGross, a.RateBP, a.Archived, now, a.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	a.UpdatedAt = now
	return nil
}

// DeleteArticle löscht einen Artikel. Bestehende Dokumente sind nicht betroffen (sie enthalten Kopien).
func (s *Store) DeleteArticle(id int64) error {
	res, err := s.db.Exec("DELETE FROM articles WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
