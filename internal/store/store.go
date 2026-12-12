// Package store is the app's SQLite database: users, sessions, audit log, and config snapshots (history and
// rollback for sources that are not in git).
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

var ErrNotFound = errors.New("not found")

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id          INTEGER PRIMARY KEY,
	username    TEXT NOT NULL UNIQUE,
	display     TEXT NOT NULL DEFAULT '',
	email       TEXT NOT NULL DEFAULT '',
	role        TEXT NOT NULL,
	provider    TEXT NOT NULL,          -- local | oidc
	subject     TEXT NOT NULL DEFAULT '', -- OIDC sub
	pw_hash     TEXT NOT NULL DEFAULT '',
	disabled    INTEGER NOT NULL DEFAULT 0,
	created_at  INTEGER NOT NULL,
	last_login  INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS users_subject ON users(provider, subject) WHERE subject != '';
CREATE TABLE IF NOT EXISTS sessions (
	id          TEXT PRIMARY KEY,       -- sha256 of the cookie value
	user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at  INTEGER NOT NULL,
	expires_at  INTEGER NOT NULL,
	edit_until  INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS audit (
	id      INTEGER PRIMARY KEY,
	ts      INTEGER NOT NULL,
	user    TEXT NOT NULL,
	action  TEXT NOT NULL,
	target  TEXT NOT NULL DEFAULT '',
	result  TEXT NOT NULL DEFAULT 'ok',
	detail  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS audit_ts ON audit(ts);
CREATE TABLE IF NOT EXISTS snapshots (
	id      INTEGER PRIMARY KEY,
	source  TEXT NOT NULL,
	rev     TEXT NOT NULL,
	ts      INTEGER NOT NULL,
	author  TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	files   TEXT NOT NULL,              -- JSON {path: content}
	UNIQUE(source, rev)
);
`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---- users

type User struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	Display   string    `json:"display"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Provider  string    `json:"provider"`
	Subject   string    `json:"-"`
	PwHash    string    `json:"-"`
	Disabled  bool      `json:"disabled"`
	CreatedAt time.Time `json:"createdAt"`
	LastLogin time.Time `json:"lastLogin"`
}

const userCols = `id, username, display, email, role, provider, subject, pw_hash, disabled, created_at, last_login`

func scanUser(r interface{ Scan(...any) error }) (*User, error) {
	u := &User{}
	var created, last int64
	err := r.Scan(&u.ID, &u.Username, &u.Display, &u.Email, &u.Role, &u.Provider, &u.Subject, &u.PwHash, &u.Disabled, &created, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.CreatedAt = time.Unix(created, 0)
	if last > 0 {
		u.LastLogin = time.Unix(last, 0)
	}
	return u, nil
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id=?`, id))
}

func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username=?`, name))
}

func (s *Store) UserBySubject(ctx context.Context, provider, sub string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE provider=? AND subject=?`, provider, sub))
}

func (s *Store) Users(ctx context.Context) ([]*User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	return n, s.db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
}

func (s *Store) CreateUser(ctx context.Context, u *User) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO users(username, display, email, role, provider, subject, pw_hash, disabled, created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		u.Username, u.Display, u.Email, u.Role, u.Provider, u.Subject, u.PwHash, u.Disabled, time.Now().Unix())
	if err != nil {
		return err
	}
	u.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) UpdateUser(ctx context.Context, u *User) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET username=?, display=?, email=?, role=?, pw_hash=?, disabled=? WHERE id=?`,
		u.Username, u.Display, u.Email, u.Role, u.PwHash, u.Disabled, u.ID)
	return err
}

func (s *Store) TouchLogin(ctx context.Context, id int64) {
	_, _ = s.db.ExecContext(ctx, `UPDATE users SET last_login=? WHERE id=?`, time.Now().Unix(), id)
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
	return err
}

func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	var n int
	return n, s.db.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE role='admin' AND disabled=0`).Scan(&n)
}

// ---- sessions

type Session struct {
	ID        string
	UserID    int64
	ExpiresAt time.Time
	EditUntil time.Time
}

func (s *Store) CreateSession(ctx context.Context, id string, userID int64, ttl time.Duration) error {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions(id, user_id, created_at, expires_at) VALUES(?,?,?,?)`, id, userID, now.Unix(), now.Add(ttl).Unix())
	return err
}

// Session returns a live session. maxAge (the current sessionTTL) also caps sessions created under a longer
// TTL, so shortening the setting takes effect for existing sessions too.
func (s *Store) Session(ctx context.Context, id string, maxAge time.Duration) (*Session, error) {
	ss := &Session{ID: id}
	var exp, edit, created int64
	err := s.db.QueryRowContext(ctx, `SELECT user_id, expires_at, edit_until, created_at FROM sessions WHERE id=?`, id).Scan(&ss.UserID, &exp, &edit, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	ss.ExpiresAt, ss.EditUntil = time.Unix(exp, 0), time.Unix(edit, 0)
	if capAt := time.Unix(created, 0).Add(maxAge); maxAge > 0 && capAt.Before(ss.ExpiresAt) {
		ss.ExpiresAt = capAt
	}
	if time.Now().After(ss.ExpiresAt) {
		_ = s.DeleteSession(ctx, id)
		return nil, ErrNotFound
	}
	return ss, nil
}

func (s *Store) SetEditUntil(ctx context.Context, id string, t time.Time) error {
	v := int64(0)
	if !t.IsZero() {
		v = t.Unix()
	}
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET edit_until=? WHERE id=?`, v, id)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id=?`, id)
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

func (s *Store) DeleteUserSessionsExcept(ctx context.Context, userID int64, keep string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=? AND id<>?`, userID, keep)
	return err
}

func (s *Store) PurgeSessions(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, time.Now().Unix())
}

// ---- audit

type AuditEntry struct {
	ID     int64     `json:"id"`
	Time   time.Time `json:"time"`
	User   string    `json:"user"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Result string    `json:"result"`
	Detail string    `json:"detail"`
}

func (s *Store) Audit(ctx context.Context, user, action, target, result, detail string) {
	_, _ = s.db.ExecContext(context.WithoutCancel(ctx), `INSERT INTO audit(ts, user, action, target, result, detail) VALUES(?,?,?,?,?,?)`,
		time.Now().Unix(), user, action, target, result, detail)
}

func (s *Store) AuditLog(ctx context.Context, limit int, before int64) ([]AuditEntry, error) {
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, ts, user, action, target, result, detail FROM audit WHERE id < ? ORDER BY id DESC LIMIT ?`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var ts int64
		if err := rows.Scan(&e.ID, &ts, &e.User, &e.Action, &e.Target, &e.Result, &e.Detail); err != nil {
			return nil, err
		}
		e.Time = time.Unix(ts, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---- snapshots

type Snapshot struct {
	Rev     string            `json:"rev"`
	Time    time.Time         `json:"time"`
	Author  string            `json:"author"`
	Message string            `json:"message"`
	Files   map[string]string `json:"-"`
}

// SaveSnapshot records a source state; a rev already stored is left as is.
func (s *Store) SaveSnapshot(ctx context.Context, source, rev, author, message string, files map[string]string) error {
	b, _ := json.Marshal(files)
	_, err := s.db.ExecContext(ctx, `INSERT INTO snapshots(source, rev, ts, author, message, files) VALUES(?,?,?,?,?,?) ON CONFLICT(source, rev) DO NOTHING`,
		source, rev, time.Now().Unix(), author, message, string(b))
	return err
}

func (s *Store) Snapshots(ctx context.Context, source string, limit int) ([]Snapshot, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT rev, ts, author, message FROM snapshots WHERE source=? ORDER BY id DESC LIMIT ?`, source, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Snapshot{}
	for rows.Next() {
		var sn Snapshot
		var ts int64
		if err := rows.Scan(&sn.Rev, &ts, &sn.Author, &sn.Message); err != nil {
			return nil, err
		}
		sn.Time = time.Unix(ts, 0)
		out = append(out, sn)
	}
	return out, rows.Err()
}

func (s *Store) SnapshotFiles(ctx context.Context, source, rev string) (map[string]string, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT files FROM snapshots WHERE source=? AND rev=?`, source, rev).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	return files, json.Unmarshal([]byte(raw), &files)
}

// PruneSnapshots keeps the newest n snapshots per source.
func (s *Store) PruneSnapshots(ctx context.Context, source string, keep int) {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM snapshots WHERE source=? AND id NOT IN (SELECT id FROM snapshots WHERE source=? ORDER BY id DESC LIMIT ?)`, source, source, keep)
}
