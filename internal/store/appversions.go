package store

// AppVersion: eine Release-Version von Billbird und wann sie in dieser Datenbank zum ersten Mal gestartet wurde.
type AppVersion struct {
	Version        string
	FirstStartedAt string // RFC 3339, UTC
}

// RecordVersion merkt sich beim Start die laufende Release-Version. Ein erneuter Start derselben Version ändert
// nichts; der erste Zeitpunkt bleibt erhalten. Entwicklungsstände ("dev") werden nicht eingetragen.
func (s *Store) RecordVersion(version string) error {
	if version == "" || version == "dev" {
		return nil
	}
	_, err := s.db.Exec("INSERT OR IGNORE INTO app_versions (version, first_started_at) VALUES (?, ?)", version, nowTS())
	return err
}

// Versions liefert alle eingesetzten Release-Versionen in der Reihenfolge ihres ersten Starts.
func (s *Store) Versions() ([]AppVersion, error) {
	rows, err := s.db.Query("SELECT version, first_started_at FROM app_versions ORDER BY first_started_at, rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AppVersion
	for rows.Next() {
		var v AppVersion
		if err := rows.Scan(&v.Version, &v.FirstStartedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
