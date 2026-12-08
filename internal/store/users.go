package store

import (
	"database/sql"
	"errors"
	"time"
)

type User struct {
	ID           int64
	Username     string
	PasswordHash string
	TOTPSecret   string
	TOTPLastStep int64
	Role         string // RoleAdmin | RoleReader
}

// Rollen: RoleAdmin darf alles, RoleReader nur lesen und exportieren (Rechteprüfung in web/readonly.go).
const (
	RoleAdmin  = "admin"
	RoleReader = "reader"
)

func (u *User) HasTOTP() bool { return u.TOTPSecret != "" }

// ReadOnly meldet einen Benutzer mit reinem Lesezugriff.
func (u *User) ReadOnly() bool { return u.Role != RoleAdmin }

func scanUser(r *sql.Row) (*User, error) {
	u := &User{}
	err := r.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.TOTPSecret, &u.TOTPLastStep, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

const userCols = "id, username, password_hash, totp_secret, totp_last_step, role"

func (s *Store) UserByName(name string) (*User, error) {
	return scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE username = ?", name))
}

func (s *Store) UserByID(id int64) (*User, error) {
	return scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE id = ?", id))
}

// Users listet alle Benutzer (ohne Passwort-Hash und Zwei-Faktor-Schlüssel).
func (s *Store) Users() ([]User, error) {
	rows, err := s.db.Query("SELECT id, username, role, totp_secret <> '' FROM users ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var totp bool
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &totp); err != nil {
			return nil, err
		}
		if totp {
			u.TOTPSecret = "*" // nur für HasTOTP
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CountUsers() (n int, err error) {
	err = s.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&n)
	return
}

func (s *Store) CreateUser(name, hash string) error { return s.CreateUserRole(name, hash, RoleAdmin) }

// CreateUserRole legt einen Benutzer mit Rolle an.
func (s *Store) CreateUserRole(name, hash, role string) error {
	if role != RoleAdmin && role != RoleReader {
		return invalidf("unbekannte Rolle %q", role)
	}
	_, err := s.db.Exec("INSERT INTO users(username, password_hash, role, created_at) VALUES(?, ?, ?, ?)", name, hash, role, nowTS())
	return err
}

// SetRole ändert die Rolle. Der letzte Benutzer mit vollem Zugriff kann nicht zum Leser werden.
func (s *Store) SetRole(id int64, role string) error {
	if role != RoleAdmin && role != RoleReader {
		return invalidf("unbekannte Rolle %q", role)
	}
	return s.withTx(func(tx *sql.Tx) error {
		if role == RoleReader {
			var others int
			if err := tx.QueryRow("SELECT COUNT(*) FROM users WHERE role = 'admin' AND id <> ?", id).Scan(&others); err != nil {
				return err
			}
			if others == 0 {
				return invalidf("mindestens ein Benutzer muss vollen Zugriff behalten")
			}
		}
		res, err := tx.Exec("UPDATE users SET role = ? WHERE id = ?", role, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) SetPassword(id int64, hash string) error {
	_, err := s.db.Exec("UPDATE users SET password_hash = ? WHERE id = ?", hash, id)
	return err
}

func (s *Store) SetTOTP(id int64, secret string) error {
	_, err := s.db.Exec("UPDATE users SET totp_secret = ?, totp_last_step = 0 WHERE id = ?", secret, id)
	return err
}

func (s *Store) SetTOTPLastStep(id, step int64) error {
	_, err := s.db.Exec("UPDATE users SET totp_last_step = ? WHERE id = ?", step, id)
	return err
}

// ---------- Sitzungen ----------

type Session struct {
	TokenHash string
	UserID    int64
	CSRF      string
	MFAOK     bool
	Flash     string
	ExpiresAt time.Time
}

func (s *Store) CreateSession(hash string, userID int64, csrf string, mfaOK bool, ttl time.Duration) error {
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash, user_id, csrf, mfa_ok, created_at, expires_at) VALUES(?, ?, ?, ?, ?, ?)`,
		hash, userID, csrf, mfaOK, nowTS(), time.Now().UTC().Add(ttl).Format(time.RFC3339))
	return err
}

func (s *Store) Session(hash string) (*Session, error) {
	se := &Session{}
	var exp string
	err := s.db.QueryRow(`SELECT token_hash, user_id, csrf, mfa_ok, flash, expires_at FROM sessions WHERE token_hash = ?`, hash).
		Scan(&se.TokenHash, &se.UserID, &se.CSRF, &se.MFAOK, &se.Flash, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	se.ExpiresAt, _ = time.Parse(time.RFC3339, exp)
	if time.Now().After(se.ExpiresAt) {
		s.DeleteSession(hash)
		return nil, ErrNotFound
	}
	return se, nil
}

func (s *Store) DeleteSession(hash string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE token_hash = ?", hash)
	return err
}

// DeleteUserSessions meldet alle anderen Sitzungen ab (z. B. nach Passwortwechsel).
func (s *Store) DeleteUserSessions(userID int64, except string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?", userID, except)
	return err
}

func (s *Store) SetFlash(hash, msg string) error {
	_, err := s.db.Exec("UPDATE sessions SET flash = ? WHERE token_hash = ?", msg, hash)
	return err
}

func (s *Store) CleanupSessions() error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE expires_at < ?", nowTS())
	return err
}

// ---------- API-Token ----------

type APIToken struct {
	ID         int64
	Name       string
	CreatedAt  string
	LastUsedAt string
}

func (s *Store) CreateAPIToken(name, hash string) error {
	_, err := s.db.Exec("INSERT INTO api_tokens(name, token_hash, created_at) VALUES(?, ?, ?)", name, hash, nowTS())
	return err
}

func (s *Store) APITokens() ([]APIToken, error) {
	rows, err := s.db.Query("SELECT id, name, created_at, last_used_at FROM api_tokens ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteAPIToken(id int64) error {
	_, err := s.db.Exec("DELETE FROM api_tokens WHERE id = ?", id)
	return err
}

func (s *Store) APITokenByHash(hash string) (*APIToken, error) {
	t := &APIToken{}
	err := s.db.QueryRow("SELECT id, name, created_at, last_used_at FROM api_tokens WHERE token_hash = ?", hash).
		Scan(&t.ID, &t.Name, &t.CreatedAt, &t.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.db.Exec("UPDATE api_tokens SET last_used_at = ? WHERE id = ?", nowTS(), t.ID)
	return t, nil
}

// ---------- Protokoll ----------

type AuditEntry struct {
	TS, Actor, Action, Entity string
	EntityID                  int64
	Detail                    string
}

func (s *Store) Audit(actor, action, entity string, id int64, detail string) {
	s.db.Exec("INSERT INTO audit_log(ts, actor, action, entity, entity_id, detail) VALUES(?, ?, ?, ?, ?, ?)",
		nowTS(), actor, action, entity, id, detail)
}

func (s *Store) AuditLog(limit int) ([]AuditEntry, error) {
	rows, err := s.db.Query("SELECT ts, actor, action, entity, entity_id, detail FROM audit_log ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.TS, &e.Actor, &e.Action, &e.Entity, &e.EntityID, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
