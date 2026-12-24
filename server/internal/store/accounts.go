package store

import (
	"database/sql"
	"errors"
	"time"
)

// The prototype has one account. Invites and more admins come later.
type Owner struct {
	Username     string
	PasswordHash string
	TOTPSecret   []byte
	TOTPLastStep int64
}

func (s *Store) CreateOwner(o Owner) error {
	_, err := s.db.Exec(`INSERT INTO owner (id, username, password_hash, totp_secret, totp_last_step) VALUES (1, ?, ?, ?, ?)`,
		o.Username, o.PasswordHash, s.box.Seal(o.TOTPSecret, "owner"), o.TOTPLastStep)
	return err
}

func (s *Store) Owner() (Owner, error) {
	var o Owner
	var sealed []byte
	err := s.db.QueryRow(`SELECT username, password_hash, totp_secret, totp_last_step FROM owner`).
		Scan(&o.Username, &o.PasswordHash, &sealed, &o.TOTPLastStep)
	if err != nil {
		return Owner{}, notFound(err)
	}
	o.TOTPSecret, err = s.box.Unseal(sealed, "owner")
	return o, err
}

// SpendTOTPStep marks a code as used and reports whether this call was first.
func (s *Store) SpendTOTPStep(step int64) (bool, error) {
	err := one(s.db.Exec(`UPDATE owner SET totp_last_step = ? WHERE totp_last_step < ?`, step, step))
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// ResetLogin removes the account and all sessions. Cameras stay.
func (s *Store) ResetLogin() error {
	_, err := s.db.Exec(`DELETE FROM sessions; DELETE FROM owner;`)
	return err
}

type Session struct {
	ID        string
	CreatedAt time.Time
	ExpiresAt time.Time
	UserAgent string
	Address   string
}

func (s *Store) AddSession(v Session, tokenHash []byte) error {
	_, err := s.db.Exec(`INSERT INTO sessions (id, token_hash, created_at, expires_at, user_agent, address) VALUES (?, ?, ?, ?, ?, ?)`,
		v.ID, tokenHash, v.CreatedAt.Unix(), v.ExpiresAt.Unix(), v.UserAgent, v.Address)
	return err
}

func (s *Store) SessionByTokenHash(hash []byte, now time.Time) (Session, error) {
	list, err := s.sessions(`token_hash = ? AND expires_at > ?`, hash, now.Unix())
	if err != nil {
		return Session{}, err
	}
	if len(list) == 0 {
		return Session{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) Sessions(now time.Time) ([]Session, error) {
	return s.sessions(`expires_at > ?`, now.Unix())
}

func (s *Store) DeleteSession(id string) error {
	return one(s.db.Exec(`DELETE FROM sessions WHERE id = ?`, id))
}

func (s *Store) sessions(where string, args ...any) ([]Session, error) {
	rows, err := s.db.Query(`SELECT id, created_at, expires_at, user_agent, address FROM sessions WHERE `+where+` ORDER BY created_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var v Session
		var created, expires int64
		if err := rows.Scan(&v.ID, &created, &expires, &v.UserAgent, &v.Address); err != nil {
			return nil, err
		}
		v.CreatedAt, v.ExpiresAt = time.Unix(created, 0), time.Unix(expires, 0)
		out = append(out, v)
	}
	return out, rows.Err()
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
