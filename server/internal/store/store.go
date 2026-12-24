// Package store keeps accounts, sessions and cameras in SQLite. Secrets are
// sealed before they are written.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"github.com/eternalteach/in-house-camera/server/internal/secret"
)

var ErrNotFound = errors.New("not found")

const schema = `
CREATE TABLE IF NOT EXISTS owner (
	id             INTEGER PRIMARY KEY CHECK (id = 1),
	username       TEXT NOT NULL,
	password_hash  TEXT NOT NULL,
	totp_secret    BLOB NOT NULL,
	totp_last_step INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sessions (
	id         TEXT PRIMARY KEY,
	token_hash BLOB NOT NULL UNIQUE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	user_agent TEXT NOT NULL,
	address    TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS cameras (
	id         TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	name       TEXT NOT NULL,
	url        BLOB,
	public_key BLOB,
	enabled    INTEGER NOT NULL,
	created_at INTEGER NOT NULL
);`

type Store struct {
	db  *sql.DB
	box *secret.Box
}

func Open(path string, box *secret.Box) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &Store{db, box}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Cameras

const (
	KindRTSP  = "rtsp"
	KindPhone = "phone"
)

type Camera struct {
	ID        string
	Kind      string
	Name      string
	URL       string // rtsp only
	PublicKey []byte // phone only, PKIX
	Enabled   bool
}

func (s *Store) AddCamera(c Camera) error {
	var url []byte
	if c.URL != "" {
		url = s.box.Seal([]byte(c.URL), "camera:"+c.ID)
	}
	_, err := s.db.Exec(`INSERT INTO cameras (id, kind, name, url, public_key, enabled, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Kind, c.Name, url, c.PublicKey, c.Enabled, time.Now().Unix())
	return err
}

func (s *Store) Cameras() ([]Camera, error) {
	rows, err := s.db.Query(`SELECT id, kind, name, url, public_key, enabled FROM cameras ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Camera
	for rows.Next() {
		var c Camera
		var url []byte
		if err := rows.Scan(&c.ID, &c.Kind, &c.Name, &url, &c.PublicKey, &c.Enabled); err != nil {
			return nil, err
		}
		if url != nil {
			plain, err := s.box.Unseal(url, "camera:"+c.ID)
			if err != nil {
				return nil, fmt.Errorf("camera %s does not open with this master key: %w", c.ID, err)
			}
			c.URL = string(plain)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SetCameraEnabled(id string, enabled bool) error {
	return one(s.db.Exec(`UPDATE cameras SET enabled = ? WHERE id = ?`, enabled, id))
}

func (s *Store) DeleteCamera(id string) error {
	return one(s.db.Exec(`DELETE FROM cameras WHERE id = ?`, id))
}

func one(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}
