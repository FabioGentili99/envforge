package state

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, registers "sqlite"
)

// Environment statuses recorded by envforge. The live truth is always read
// from Docker labels; these record what envforge last did (ADR-0013).
const (
	StatusStarting = "starting" // up in progress (or interrupted)
	StatusUp       = "up"
	StatusFailed   = "failed" // last up failed
	StatusDown     = "down"
)

// Event kinds.
const (
	EventUp         = "up"
	EventUpFailed   = "up-failed"
	EventDown       = "down"
	EventReconcile  = "reconcile"  // changed by `envforge doctor`
	EventChaos      = "chaos"      // a fault injected or healed by `envforge chaos`
	EventExperiment = "experiment" // a run of `envforge experiment`
	EventSnapshot   = "snapshot"   // a snapshot saved or restored (ADR-0043)
)

// Environment is the recorded metadata of an environment.
type Environment struct {
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	SpecPath  string    `json:"specPath"` // absolute path of the spec used by the last up
	SpecHash  string    `json:"specHash"` // sha256 of that spec file's content
	Nodes     []string  `json:"nodes"`    // node names declared by that spec, sorted
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Event is one entry of an environment's history.
type Event struct {
	Env      string        `json:"env"`
	Kind     string        `json:"kind"`
	At       time.Time     `json:"at"`
	Duration time.Duration `json:"durationNs"`
	Detail   string        `json:"detail"`
}

// Store persists environment metadata in SQLite.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Home returns envforge's data directory: $ENVFORGE_HOME, or ~/.envforge.
func Home() (string, error) {
	if h := os.Getenv("ENVFORGE_HOME"); h != "" {
		return h, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".envforge"), nil
}

// DefaultPath returns the location of the state database.
func DefaultPath() (string, error) {
	h, err := Home()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, "state.db"), nil
}

// migrations are applied in order; PRAGMA user_version records how many ran.
// Never edit a released migration: append a new one.
var migrations = []string{
	`CREATE TABLE environments (
		name       TEXT PRIMARY KEY,
		status     TEXT NOT NULL,
		spec_path  TEXT NOT NULL DEFAULT '',
		spec_hash  TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);
	CREATE TABLE events (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		env         TEXT NOT NULL,
		kind        TEXT NOT NULL,
		at          TEXT NOT NULL,
		duration_ms INTEGER NOT NULL DEFAULT 0,
		detail      TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX events_env_at ON events(env, at);`,
	// 2: expected node names, so missing containers can be detected.
	`ALTER TABLE environments ADD COLUMN nodes TEXT NOT NULL DEFAULT '';`,
}

// Open opens (creating if needed) the state database at path and migrates it.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// busy_timeout: wait instead of failing if another envforge process holds the lock.
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite allows one writer; keep it simple
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("state database %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("created by a newer envforge (schema %d, this build knows %d)", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			_ = tx.Rollback() // the migration error is what matters
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			_ = tx.Rollback() // the migration error is what matters
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// UpStarted records the start of `up` with the spec file it uses and the
// nodes that spec declares.
func (s *Store) UpStarted(env, specPath string, specContent []byte, nodes []string) error {
	now := s.timestamp()
	sorted := slices.Sorted(slices.Values(nodes))
	_, err := s.db.Exec(`
		INSERT INTO environments (name, status, spec_path, spec_hash, nodes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET status = excluded.status, spec_path = excluded.spec_path,
			spec_hash = excluded.spec_hash, nodes = excluded.nodes, updated_at = excluded.updated_at`,
		env, StatusStarting, specPath, Hash(specContent), strings.Join(sorted, ","), now, now)
	return err
}

// UpFinished records the outcome of `up`.
func (s *Store) UpFinished(env string, took time.Duration, upErr error) error {
	status, kind, detail := StatusUp, EventUp, ""
	if upErr != nil {
		status, kind, detail = StatusFailed, EventUpFailed, firstLine(upErr.Error())
	}
	return s.setStatus(env, status, kind, took, detail)
}

// Down records `down`.
func (s *Store) Down(env string, took time.Duration) error {
	return s.setStatus(env, StatusDown, EventDown, took, "")
}

// Reconcile records a status set by `envforge doctor`, creating the
// environment if envforge had no record of it.
func (s *Store) Reconcile(env, status, reason string) error {
	now := s.timestamp()
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO environments (name, status, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		env, status, now, now); err != nil {
		return err
	}
	return s.setStatus(env, status, EventReconcile, 0, reason)
}

// Chaos records a chaos action (ADR-0034) in the history. The environment's
// status doesn't change: a fault is temporary and reverts itself.
func (s *Store) Chaos(env, detail string) error {
	return s.event(env, EventChaos, 0, detail)
}

// Experiment records the outcome of a chaos experiment (ADR-0036).
func (s *Store) Experiment(env string, took time.Duration, detail string) error {
	return s.event(env, EventExperiment, took, detail)
}

// Snapshot records a saved or restored snapshot.
func (s *Store) Snapshot(env, detail string) error {
	return s.event(env, EventSnapshot, 0, detail)
}

// event appends to the history without changing the environment's status.
func (s *Store) event(env, kind string, took time.Duration, detail string) error {
	_, err := s.db.Exec(`INSERT INTO events (env, kind, at, duration_ms, detail) VALUES (?, ?, ?, ?, ?)`,
		env, kind, s.timestamp(), took.Milliseconds(), detail)
	return err
}

func (s *Store) setStatus(env, status, kind string, took time.Duration, detail string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	now := s.timestamp()
	res, err := tx.Exec(`UPDATE environments SET status = ?, updated_at = ? WHERE name = ?`, status, now, env)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := tx.Exec(`INSERT INTO environments (name, status, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			env, status, now, now); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO events (env, kind, at, duration_ms, detail) VALUES (?, ?, ?, ?, ?)`,
		env, kind, now, took.Milliseconds(), detail); err != nil {
		return err
	}
	return tx.Commit()
}

// Environments returns all recorded environments, sorted by name.
func (s *Store) Environments() ([]Environment, error) {
	rows, err := s.db.Query(`SELECT name, status, spec_path, spec_hash, nodes, created_at, updated_at FROM environments ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Environment
	for rows.Next() {
		var e Environment
		var nodes, created, updated string
		if err := rows.Scan(&e.Name, &e.Status, &e.SpecPath, &e.SpecHash, &nodes, &created, &updated); err != nil {
			return nil, err
		}
		if nodes != "" {
			e.Nodes = strings.Split(nodes, ",")
		}
		e.CreatedAt, e.UpdatedAt = parseTime(created), parseTime(updated)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Get returns one environment; ok is false if it is unknown.
func (s *Store) Get(env string) (e Environment, ok bool, err error) {
	all, err := s.Environments()
	for _, x := range all {
		if x.Name == env {
			return x, true, err
		}
	}
	return Environment{}, false, err
}

// Events returns the most recent events, newest first. An empty env means all
// environments. limit <= 0 means no limit.
func (s *Store) Events(env string, limit int) ([]Event, error) {
	q := `SELECT env, kind, at, duration_ms, detail FROM events`
	var args []any
	if env != "" {
		q += ` WHERE env = ?`
		args = append(args, env)
	}
	q += ` ORDER BY id DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at string
		var ms int64
		if err := rows.Scan(&e.Env, &e.Kind, &at, &ms, &e.Detail); err != nil {
			return nil, err
		}
		e.At, e.Duration = parseTime(at), time.Duration(ms)*time.Millisecond
		out = append(out, e)
	}
	return out, rows.Err()
}

// Hash returns the hex sha256 of a spec file's content.
func Hash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// SpecChanged reports whether the spec file recorded for e differs from its
// content at the last up. A missing file counts as unchanged (unknown).
func SpecChanged(e Environment) bool {
	if e.SpecPath == "" || e.SpecHash == "" {
		return false
	}
	data, err := os.ReadFile(e.SpecPath)
	if errors.Is(err, os.ErrNotExist) || err != nil {
		return false
	}
	return Hash(data) != e.SpecHash
}

func (s *Store) timestamp() string { return s.now().UTC().Format(time.RFC3339Nano) }

func parseTime(v string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v)
	return t
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
