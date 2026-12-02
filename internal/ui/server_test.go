package ui

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"github.com/FabioGentili99/envforge/internal/dockertest"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/state"
)

func node(env, name, deps string, st container.ContainerState) container.Summary {
	l := labels.ForEnv(env)
	l[labels.Node] = name
	if deps != "" {
		l[labels.DependsOn] = deps
	}
	return container.Summary{ID: env + "-" + name, Names: []string{"/" + env + "-" + name}, Image: "img", Labels: l, State: st}
}

func newServer(t *testing.T) (*Server, *dockertest.Fake) {
	t.Helper()
	st, err := state.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := dockertest.New()
	f.Containers = []container.Summary{
		node("shop", "users", "", container.StateRunning),
		node("shop", "orders", "users", container.StateRunning),
		node("shop", "gateway", "users,orders", container.StateExited),
	}
	if err := st.UpStarted("shop", "/x/envforge.yaml", []byte("x"), []string{"gateway", "orders", "users"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpFinished("shop", time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.UpStarted("old", "/y/envforge.yaml", []byte("y"), []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Down("old", time.Second); err != nil {
		t.Fatal(err)
	}
	return &Server{Docker: f, State: st, SnapshotsDir: t.TempDir()}, f
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "http://localhost:4173"+path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestEnvironments(t *testing.T) {
	s, _ := newServer(t)
	w := get(t, s.Handler(), "/api/environments")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var envs []EnvSummary
	if err := json.Unmarshal(w.Body.Bytes(), &envs); err != nil {
		t.Fatal(err)
	}
	got := map[string]EnvSummary{}
	for _, e := range envs {
		got[e.Name] = e
	}
	if e := got["shop"]; e.Status != "degraded" || e.Running != 2 || e.Nodes != 3 {
		t.Errorf("shop = %+v, want degraded 2/3", e)
	}
	if e := got["old"]; e.Status != state.StatusDown {
		t.Errorf("old = %+v, want down", e)
	}
}

// The page reads every list's length: none may be null, even when empty.
func TestDetailHasNoNullLists(t *testing.T) {
	s, _ := newServer(t)
	w := get(t, s.Handler(), "/api/environments/shop")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"nodes", "alerts", "faults", "snapshots", "links", "history"} {
		if _, ok := raw[k].([]any); !ok {
			t.Errorf("%s = %v, want a list", k, raw[k])
		}
	}
	var d EnvDetail
	_ = json.Unmarshal(w.Body.Bytes(), &d)
	if d.Status != "degraded" || len(d.Nodes) != 3 {
		t.Errorf("detail status %q with %d nodes, want degraded with 3", d.Status, len(d.Nodes))
	}
	for _, n := range d.Nodes {
		if n.Node == "gateway" && strings.Join(n.DependsOn, ",") != "orders,users" && strings.Join(n.DependsOn, ",") != "users,orders" {
			t.Errorf("gateway depends on %v", n.DependsOn)
		}
	}
}

func TestUnknownEnvironment(t *testing.T) {
	s, _ := newServer(t)
	if w := get(t, s.Handler(), "/api/environments/nope"); w.Code != http.StatusNotFound {
		t.Errorf("status %d, want 404", w.Code)
	}
}

// A page on another site must not reach the API through DNS rebinding.
func TestOnlyLocalhost(t *testing.T) {
	s, _ := newServer(t)
	for host, want := range map[string]int{
		"localhost:4173": http.StatusOK, "127.0.0.1:4173": http.StatusOK, "[::1]:4173": http.StatusOK,
		"evil.example": http.StatusForbidden, "evil.example:4173": http.StatusForbidden,
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/environments", nil)
		r.Host = host
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("Host %s: status %d, want %d", host, w.Code, want)
		}
	}
}

func TestAppIsServed(t *testing.T) {
	s, _ := newServer(t)
	for _, p := range []string{"/", "/some/client/route"} {
		w := get(t, s.Handler(), p)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<title>envforge</title>") {
			t.Errorf("%s: status %d, body %.80q", p, w.Code, w.Body.String())
		}
	}
}

func TestLiveEventsStream(t *testing.T) {
	s, _ := newServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)+"/api/environments/shop/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content type %q", ct)
	}
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(line, `data: {"name":"shop"`) {
		t.Errorf("first message %.80q", line)
	}
}

func TestSSELinesSplitsWrites(t *testing.T) {
	w := httptest.NewRecorder()
	s := &sseLines{w: w, f: w}
	_, _ = s.Write([]byte("db | one\ndb | t"))
	_, _ = s.Write([]byte("wo\n"))
	if got, want := w.Body.String(), "data: \"db | one\"\n\ndata: \"db | two\"\n\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
