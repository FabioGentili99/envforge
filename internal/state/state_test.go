package state

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nested", "state.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	clock := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	return s, path
}

func TestLifecycle(t *testing.T) {
	s, _ := openTest(t)

	if err := s.UpStarted("etl", "/specs/etl.yaml", []byte("v1"), []string{"db", "api"}); err != nil {
		t.Fatal(err)
	}
	if e, ok, _ := s.Get("etl"); !ok || e.Status != StatusStarting || e.SpecHash != Hash([]byte("v1")) || !slices.Equal(e.Nodes, []string{"api", "db"}) {
		t.Fatalf("after UpStarted: %+v ok=%v", e, ok)
	}
	if err := s.UpFinished("etl", 12*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Down("etl", 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.UpStarted("etl", "/specs/etl.yaml", []byte("v2"), []string{"db", "api"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpFinished("etl", time.Second, errors.New("node db is unhealthy\nmore details")); err != nil {
		t.Fatal(err)
	}

	e, _, _ := s.Get("etl")
	if e.Status != StatusFailed || !e.UpdatedAt.After(e.CreatedAt) {
		t.Errorf("environment = %+v", e)
	}
	events, err := s.Events("etl", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("events = %+v, want 3", events)
	}
	if events[0].Kind != EventUpFailed || events[0].Detail != "node db is unhealthy" {
		t.Errorf("newest event = %+v, want up-failed with the first error line", events[0])
	}
	if events[2].Kind != EventUp || events[2].Duration != 12*time.Second {
		t.Errorf("oldest event = %+v", events[2])
	}
	if got, _ := s.Events("", 1); len(got) != 1 {
		t.Errorf("limit not applied: %d events", len(got))
	}
}

func TestReconcileCreatesUnknownEnvironment(t *testing.T) {
	s, _ := openTest(t)
	if err := s.Reconcile("ghost", StatusUp, "found running containers"); err != nil {
		t.Fatal(err)
	}
	e, ok, _ := s.Get("ghost")
	if !ok || e.Status != StatusUp {
		t.Fatalf("got %+v ok=%v", e, ok)
	}
	ev, _ := s.Events("ghost", 0)
	if len(ev) != 1 || ev[0].Kind != EventReconcile || ev[0].Detail != "found running containers" {
		t.Errorf("events = %+v", ev)
	}
}

func TestReopenKeepsDataAndSkipsMigrations(t *testing.T) {
	s, path := openTest(t)
	if err := s.UpStarted("a", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	if _, ok, _ := s2.Get("a"); !ok {
		t.Error("data lost after reopen")
	}
}

// A database created by an older envforge must be upgraded in place.
func TestMigratesOlderSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{migrations[0], `PRAGMA user_version = 1`,
		`INSERT INTO environments (name, status, created_at, updated_at) VALUES ('old', 'up', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open on a version-1 database: %v", err)
	}
	defer s.Close()
	e, ok, err := s.Get("old")
	if err != nil || !ok || e.Status != StatusUp || len(e.Nodes) != 0 {
		t.Errorf("after migration: %+v ok=%v err=%v", e, ok, err)
	}
}

func TestSpecChanged(t *testing.T) {
	p := filepath.Join(t.TempDir(), "envforge.yaml")
	if err := os.WriteFile(p, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := Environment{SpecPath: p, SpecHash: Hash([]byte("v1"))}
	if SpecChanged(e) {
		t.Error("unchanged spec reported as changed")
	}
	if err := os.WriteFile(p, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !SpecChanged(e) {
		t.Error("changed spec not detected")
	}
	if SpecChanged(Environment{SpecPath: p + ".missing", SpecHash: "x"}) {
		t.Error("missing file must not count as changed")
	}
}

func TestHomeOverride(t *testing.T) {
	t.Setenv("ENVFORGE_HOME", filepath.Join("x", "y"))
	p, err := DefaultPath()
	if err != nil || p != filepath.Join("x", "y", "state.db") {
		t.Errorf("DefaultPath() = %q, %v", p, err)
	}
}
