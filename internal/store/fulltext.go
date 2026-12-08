package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"

	"billbird/internal/textextract"
)

// Volltextsuche im Belegarchiv (FTS5-Tabelle receipt_fts, gepflegt durch Trigger, siehe Migration).

// ftsQuery macht aus einer Eingabe eine FTS5-Abfrage: jedes Wort muss vorkommen, als Wortanfang
// („büro“ findet „Büromaterial“). Sonderzeichen der FTS-Syntax werden nicht ausgewertet. "" = nichts suchbar.
func ftsQuery(q string) string {
	var terms []string
	for _, w := range strings.FieldsFunc(q, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		terms = append(terms, `"`+w+`"*`)
		if len(terms) == 12 {
			break
		}
	}
	return strings.Join(terms, " ")
}

// fulltextCond ist die Bedingung „Beleg r passt im Volltext“ ("" ohne suchbare Wörter).
func fulltextCond(q string) (string, []any) {
	fq := ftsQuery(q)
	if fq == "" {
		return "", nil
	}
	return "r.id IN (SELECT rowid FROM receipt_fts WHERE receipt_fts MATCH ?)", []any{fq}
}

// ReceiptSnippet liefert die Fundstelle im Volltext eines Belegs (Treffer in »…«), "" ohne Treffer.
func (s *Store) ReceiptSnippet(id int64, q string) string {
	fq := ftsQuery(q)
	if fq == "" {
		return ""
	}
	var snip string
	s.db.QueryRow("SELECT snippet(receipt_fts, 0, '»', '«', '…', 12) FROM receipt_fts WHERE receipt_fts MATCH ? AND rowid = ?", fq, id).Scan(&snip)
	return snip
}

// IndexPendingFiles liest den Text von Belegdateien, die noch nicht gelesen sind (z. B. nach dem Update oder dem
// Einspielen einer älteren Sicherung). Gibt die Zahl der gelesenen Dateien zurück; bricht bei ctx-Ende ab.
func (s *Store) IndexPendingFiles(ctx context.Context) (int, error) {
	n := 0
	for ctx.Err() == nil {
		var id int64
		var name, mime string
		var data []byte
		err := s.db.QueryRow("SELECT id, name, mime, data FROM receipt_files WHERE text IS NULL LIMIT 1").Scan(&id, &name, &mime, &data)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return n, nil
			}
			return n, err
		}
		if _, err := s.db.Exec("UPDATE receipt_files SET text = ? WHERE id = ?", textextract.Text(name, mime, data), id); err != nil {
			return n, err
		}
		n++
	}
	return n, ctx.Err()
}
