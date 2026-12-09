package store

import (
	"database/sql"
	"encoding/json"
	"time"
)

// Kleinunternehmer-Status je Zeitraum (§ 19 UStG). Der Status kann wechseln – zum Jahreswechsel, wenn die Grenze
// im Vorjahr überschritten wurde, oder (seit 2025) mitten im Jahr beim Überschreiten von 100.000 €. Auswertungen
// vergangener Zeiträume müssen mit dem damaligen Status rechnen: Vorsteuer und die Anschaffungskosten von
// Anlagegütern hängen davon ab.
//
// Gespeichert werden die Wechsel (Tabelle small_business_changes): „ab valid_from gilt small_business“. Wechsel
// wechseln sich ab (jeder ändert den Status), deshalb gilt vor dem ersten Wechsel das Gegenteil. Ohne Wechsel gilt
// die Einstellung für alle Zeiträume. Die Einstellung Settings.SmallBusiness ist immer der Status von heute
// (loadSettings leitet ihn aus den Wechseln ab), damit ein vorgemerkter Wechsel pünktlich greift.

// SmallBusinessChange ist ein Wechsel des Status ab einem Tag.
type SmallBusinessChange struct {
	From          string // JJJJ-MM-TT, erster Tag mit dem neuen Status
	SmallBusiness bool
	CreatedAt     string
}

// SmallBusinessTimeline ist der Status über die Zeit.
type SmallBusinessTimeline struct {
	Base    bool                  // Status vor dem ersten Wechsel (ohne Wechsel: immer)
	Changes []SmallBusinessChange // aufsteigend nach Datum
}

// At liefert den Status an einem Tag (JJJJ-MM-TT; längere Zeitangaben werden auf den Tag gekürzt).
func (t SmallBusinessTimeline) At(date string) bool {
	if len(date) > 10 {
		date = date[:10]
	}
	v := t.Base
	for _, c := range t.Changes {
		if c.From > date {
			break
		}
		v = c.SmallBusiness
	}
	return v
}

// InYear meldet, ob im Jahr (JJJJ) an mindestens einem Tag Kleinunternehmer- bzw. Regelbesteuerung galt.
func (t SmallBusinessTimeline) InYear(year string) (small, regular bool) {
	mark := func(v bool) {
		if v {
			small = true
		} else {
			regular = true
		}
	}
	mark(t.At(year + "-01-01"))
	for _, c := range t.Changes {
		if c.From > year+"-01-01" && c.From <= year+"-12-31" {
			mark(c.SmallBusiness)
		}
	}
	return
}

// SmallBusinessPeriod ist ein Zeitraum mit einheitlichem Status (From/To leer = offen).
type SmallBusinessPeriod struct {
	From, To      string
	SmallBusiness bool
}

// Periods liefert die Zeiträume in zeitlicher Reihenfolge.
func (t SmallBusinessTimeline) Periods() []SmallBusinessPeriod {
	out := []SmallBusinessPeriod{{SmallBusiness: t.Base}}
	for _, c := range t.Changes {
		d, _ := time.Parse("2006-01-02", c.From)
		out[len(out)-1].To = d.AddDate(0, 0, -1).Format("2006-01-02")
		out = append(out, SmallBusinessPeriod{From: c.From, SmallBusiness: c.SmallBusiness})
	}
	return out
}

type rowQuerier interface {
	QueryRow(string, ...any) *sql.Row
}

// statusToday leitet den heutigen Status aus den Wechseln ab; ok = false, wenn es keine gibt.
func statusToday(q rowQuerier) (small, ok bool) {
	var v bool
	if q.QueryRow("SELECT small_business FROM small_business_changes WHERE valid_from <= ? ORDER BY valid_from DESC LIMIT 1", Today()).Scan(&v) == nil {
		return v, true
	}
	if q.QueryRow("SELECT small_business FROM small_business_changes ORDER BY valid_from LIMIT 1").Scan(&v) == nil {
		return !v, true // alle Wechsel liegen in der Zukunft
	}
	return false, false
}

func loadTimeline(q querier) (SmallBusinessTimeline, error) {
	rows, err := q.Query("SELECT valid_from, small_business, created_at FROM small_business_changes ORDER BY valid_from")
	if err != nil {
		return SmallBusinessTimeline{}, err
	}
	var t SmallBusinessTimeline
	for rows.Next() {
		var c SmallBusinessChange
		if err := rows.Scan(&c.From, &c.SmallBusiness, &c.CreatedAt); err != nil {
			rows.Close()
			return t, err
		}
		t.Changes = append(t.Changes, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return t, err
	}
	if len(t.Changes) > 0 {
		t.Base = !t.Changes[0].SmallBusiness
		return t, nil
	}
	set, err := loadSettings(q)
	t.Base = set.SmallBusiness
	return t, err
}

// SmallBusinessTimeline liefert den Status über die Zeit.
func (s *Store) SmallBusinessTimeline() (SmallBusinessTimeline, error) { return loadTimeline(s.db) }

// SmallBusinessAt liefert den Status an einem Tag.
func (s *Store) SmallBusinessAt(date string) (bool, error) {
	t, err := loadTimeline(s.db)
	return t.At(date), err
}

// syncSettingsStatus schreibt den Status von heute in die gespeicherte Einstellung (für den Fall, dass alle
// Wechsel gelöscht werden: dann gilt sie wieder für alle Zeiträume).
func syncSettingsStatus(tx *sql.Tx, small bool) error {
	var data string
	if err := tx.QueryRow("SELECT data FROM settings WHERE id = 1").Scan(&data); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	m := map[string]any{}
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		return err
	}
	m["small_business"] = small
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE settings SET data = ? WHERE id = 1", string(b))
	return err
}

// AddSmallBusinessChange trägt einen Wechsel ein: ab from gilt small. Er muss nach dem letzten Wechsel liegen und
// den Status an diesem Tag tatsächlich ändern. Der erste Wechsel legt beide Seiten fest (davor gilt das Gegenteil)
// – so lässt sich auch ein Wechsel nachtragen, der vor Einführung der Zeiträume stattfand. Festgeschriebene Rechnungen bleiben unberührt; Auswertungen rechnen
// danach mit dem Status des jeweiligen Zeitraums.
func (s *Store) AddSmallBusinessChange(from string, small bool) error {
	d, err := time.ParseInLocation("2006-01-02", from, Loc)
	if err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return invalidf("Datum des Wechsels ist ungültig")
	}
	return s.withTx(func(tx *sql.Tx) error {
		t, err := loadTimeline(tx)
		if err != nil {
			return err
		}
		if n := len(t.Changes); n > 0 && from <= t.Changes[n-1].From {
			return invalidf("ein Wechsel muss nach dem letzten Wechsel (%s) liegen – sonst zuerst diesen löschen", germanDate(t.Changes[n-1].From))
		}
		if len(t.Changes) > 0 && t.At(from) == small {
			return invalidf("am %s gilt bereits %s", germanDate(from), smallBusinessName(small))
		}
		if _, err := tx.Exec("INSERT INTO small_business_changes(valid_from, small_business, created_at) VALUES(?,?,?)", from, small, nowTS()); err != nil {
			return err
		}
		t.Changes = append(t.Changes, SmallBusinessChange{From: from, SmallBusiness: small})
		if len(t.Changes) == 1 {
			t.Base = !small
		}
		return syncSettingsStatus(tx, t.At(Today()))
	})
}

// DeleteLastSmallBusinessChange löscht den jüngsten Wechsel (nur den, damit sich die Wechsel weiter abwechseln).
func (s *Store) DeleteLastSmallBusinessChange() (*SmallBusinessChange, error) {
	var out *SmallBusinessChange
	err := s.withTx(func(tx *sql.Tx) error {
		t, err := loadTimeline(tx)
		if err != nil {
			return err
		}
		n := len(t.Changes)
		if n == 0 {
			return invalidf("es ist kein Wechsel eingetragen")
		}
		last := t.Changes[n-1]
		if _, err := tx.Exec("DELETE FROM small_business_changes WHERE valid_from = ?", last.From); err != nil {
			return err
		}
		t.Changes = t.Changes[:n-1]
		out = &last
		return syncSettingsStatus(tx, t.At(Today()))
	})
	return out, err
}

// SetSmallBusiness übernimmt den Status aus dem Einstellungsformular.
//   - Ohne Datum: Weicht small vom heutigen Status ab, gilt er ab heute. Ausnahme Ersteinrichtung: Gibt es noch
//     keine Wechsel, keine festgeschriebenen Rechnungen und keine Belege, gilt er einfach für alle Zeiträume
//     (changed = false; gespeichert wird er dann mit SaveSettings).
//   - Mit Datum: Ab from gilt small. Ohne bisherige Wechsel ist das immer ein Eintrag (davor gilt das Gegenteil,
//     auch zum Nachtragen); sonst muss er nach dem letzten Wechsel liegen und den Status ändern (sonst Fehler).
func (s *Store) SetSmallBusiness(small bool, from string) (changed bool, err error) {
	t, err := loadTimeline(s.db)
	if err != nil {
		return false, err
	}
	if from == "" {
		if t.At(Today()) == small {
			return false, nil
		}
		if len(t.Changes) == 0 {
			var used int
			s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM invoices WHERE finalized_at IS NOT NULL) + (SELECT COUNT(*) FROM receipts)`).Scan(&used)
			if used == 0 {
				return false, nil
			}
		}
		return true, s.AddSmallBusinessChange(Today(), small)
	}
	return true, s.AddSmallBusinessChange(from, small) // meldet auch „gilt bereits“ und falsche Reihenfolge
}

func smallBusinessName(small bool) string {
	if small {
		return "die Kleinunternehmerregelung"
	}
	return "die Regelbesteuerung (mit Umsatzsteuer)"
}
