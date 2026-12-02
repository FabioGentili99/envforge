package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRunner records commands instead of running them.
type fakeRunner struct {
	mu    sync.Mutex
	runs  [][]string
	block chan struct{} // when set, Run waits for it (or cancellation)
	fail  string        // Run fails for commands starting with this
}

func (f *fakeRunner) Run(ctx context.Context, args []string, out io.Writer) error {
	f.mu.Lock()
	f.runs = append(f.runs, args)
	f.mu.Unlock()
	fmt.Fprintf(out, "ran %s\n", strings.Join(args, " "))
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if f.fail != "" && args[0] == f.fail {
		return errors.New("boom")
	}
	return nil
}

func (f *fakeRunner) Validate(_ string, data []byte) (SpecInfo, error) {
	s := string(data)
	if strings.Contains(s, "bad") {
		return SpecInfo{}, errors.New("nodes[0].image: required")
	}
	name, _, _ := strings.Cut(strings.TrimPrefix(s, "name: "), "\n")
	return SpecInfo{Name: name, Nodes: 1}, nil
}

func (f *fakeRunner) commands() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.runs...)
}

// actionServer has a "shop" environment whose spec is a real file.
func actionServer(t *testing.T) (*Server, *fakeRunner, string) {
	t.Helper()
	s, _ := newServer(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "envforge.yaml")
	if err := os.WriteFile(path, []byte("name: shop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "experiments"), 0o755); err != nil {
		t.Fatal(err)
	}
	exp := "apiVersion: envforge/v1\nkind: Experiment\nname: users-latency\nsteadyState:\n- name: up\n  query: vector(1)\n  above: 0\nfaults:\n- latency: {node: users, delay: 100ms}\nduration: 10s\n"
	if err := os.WriteFile(filepath.Join(dir, "experiments", "users-latency.yaml"), []byte(exp), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.State.UpStarted("shop", path, []byte("x"), []string{"gateway", "orders", "users@pi1"}); err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{}
	s.Runner = r
	return s, r, path
}

func send(t *testing.T, h http.Handler, method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://localhost:4173"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Envforge", "1")
	for k, v := range header {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// waitJobs waits until the server has no running job.
func waitJobs(t *testing.T, s *Server, env string) []Job {
	t.Helper()
	for i := 0; i < 200; i++ {
		jobs := s.jobs.forEnv(env)
		running := false
		for _, j := range jobs {
			running = running || j.Running
		}
		if !running {
			return jobs
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("jobs still running")
	return nil
}

func TestActionCommands(t *testing.T) {
	for _, tc := range []struct {
		req  string
		want [][]string
	}{
		{`{"action":"up"}`, [][]string{{"up", "-f", "SPEC"}}},
		{`{"action":"down"}`, [][]string{{"down", "--env", "shop"}}},
		{`{"action":"down","volumes":true}`, [][]string{{"down", "--env", "shop", "--volumes"}}},
		{`{"action":"restart"}`, [][]string{{"down", "--env", "shop"}, {"up", "-f", "SPEC"}}},
		{`{"action":"heal"}`, [][]string{{"chaos", "heal", "--env", "shop"}}},
		{`{"action":"heal","node":"users"}`, [][]string{{"chaos", "heal", "--env", "shop", "--", "users"}}},
		{`{"action":"chaos","kind":"latency","node":"users","value":"200ms","jitter":"20ms","duration":"2m"}`,
			[][]string{{"chaos", "latency", "--env", "shop", "--duration", "2m", "--jitter", "20ms", "--", "users", "200ms"}}},
		{`{"action":"chaos","kind":"loss","node":"orders","value":"30%"}`, [][]string{{"chaos", "loss", "--env", "shop", "--", "orders", "30"}}},
		{`{"action":"chaos","kind":"kill","node":"orders","duration":"0"}`, [][]string{{"chaos", "kill", "--env", "shop", "--duration", "0", "--", "orders"}}},
		{`{"action":"chaos","kind":"stress","node":"orders","cpu":2,"memory":"64Mi"}`, [][]string{{"chaos", "stress", "--env", "shop", "--cpu", "2", "--memory", "64Mi", "--", "orders"}}},
		{`{"action":"chaos","kind":"partition","node":"orders","others":["users","gateway"]}`, [][]string{{"chaos", "partition", "--env", "shop", "--", "orders", "users,gateway"}}},
		{`{"action":"chaos","kind":"restart","node":"gateway","duration":"1m"}`, [][]string{{"chaos", "restart", "--env", "shop", "--", "gateway"}}},
		{`{"action":"experiment","file":"experiments/users-latency.yaml"}`, [][]string{{"experiment", "run", "--env", "shop", "--", "EXP"}}},
	} {
		s, r, path := actionServer(t)
		w := send(t, s.Handler(), http.MethodPost, "/api/environments/shop/actions", tc.req, nil)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d: %s", tc.req, w.Code, w.Body)
			continue
		}
		waitJobs(t, s, "shop")
		exp := filepath.Join(filepath.Dir(path), "experiments", "users-latency.yaml")
		for _, c := range tc.want {
			for i := range c {
				c[i] = map[string]string{"SPEC": path, "EXP": exp}[c[i]] + map[bool]string{true: c[i]}[c[i] != "SPEC" && c[i] != "EXP"]
			}
		}
		if got := r.commands(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", tc.req, got, tc.want)
		}
	}
}

// Values that aren't what they claim must never reach the command line:
// a node named "--volumes" would otherwise be read as a flag.
func TestActionRejectsBadValues(t *testing.T) {
	for _, req := range []string{
		`{"action":"chaos","kind":"pause","node":"--volumes"}`,
		`{"action":"chaos","kind":"pause","node":"db"}`,
		`{"action":"chaos","kind":"latency","node":"users","value":"-1s"}`,
		`{"action":"chaos","kind":"latency","node":"users","value":"lots"}`,
		`{"action":"chaos","kind":"loss","node":"users","value":"150"}`,
		`{"action":"chaos","kind":"pause","node":"users","duration":"forever"}`,
		`{"action":"chaos","kind":"stress","node":"users","memory":"a lot"}`,
		`{"action":"chaos","kind":"partition","node":"users","others":["users"]}`,
		`{"action":"chaos","kind":"partition","node":"users","others":["x;rm"]}`,
		`{"action":"chaos","kind":"fork-bomb","node":"users"}`,
		`{"action":"experiment","file":"../../etc/passwd"}`,
		`{"action":"exec","node":"users"}`,
		`{"action":"up","args":["--keep-on-failure"]}`,
	} {
		s, r, _ := actionServer(t)
		w := send(t, s.Handler(), http.MethodPost, "/api/environments/shop/actions", req, nil)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", req, w.Code)
		}
		if len(r.commands()) != 0 {
			t.Errorf("%s: ran %q", req, r.commands())
		}
	}
}

// Another site can POST to localhost, but can't add the custom header.
func TestActionGuard(t *testing.T) {
	for name, header := range map[string]map[string]string{
		"no header":      {"X-Envforge": ""},
		"cross origin":   {"Origin": "https://evil.example"},
		"cross site":     {"Sec-Fetch-Site": "cross-site"},
		"same site only": {"Sec-Fetch-Site": "same-site"},
	} {
		s, r, _ := actionServer(t)
		w := send(t, s.Handler(), http.MethodPost, "/api/environments/shop/actions", `{"action":"down"}`, header)
		if w.Code != http.StatusForbidden || len(r.commands()) != 0 {
			t.Errorf("%s: status %d, ran %q", name, w.Code, r.commands())
		}
	}
	s, _, _ := actionServer(t)
	ok := map[string]string{"Origin": "http://localhost:4173", "Sec-Fetch-Site": "same-origin"}
	if w := send(t, s.Handler(), http.MethodPost, "/api/environments/shop/actions", `{"action":"down"}`, ok); w.Code != http.StatusOK {
		t.Errorf("same origin: status %d: %s", w.Code, w.Body)
	}
}

func TestActionNotOnSystemEnvs(t *testing.T) {
	s, _, _ := actionServer(t)
	for _, env := range []string{"platform", "agents-pi1", "nope"} {
		if w := send(t, s.Handler(), http.MethodPost, "/api/environments/"+env+"/actions", `{"action":"down"}`, nil); w.Code < 400 {
			t.Errorf("%s: status %d", env, w.Code)
		}
	}
}

func TestReadOnlyHasNoActions(t *testing.T) {
	s, _ := newServer(t)
	if w := send(t, s.Handler(), http.MethodPost, "/api/environments/shop/actions", `{"action":"down"}`, nil); w.Code < 400 {
		t.Errorf("status %d, want an error", w.Code)
	}
}

func TestOneJobPerEnvironment(t *testing.T) {
	s, r, _ := actionServer(t)
	r.block = make(chan struct{})
	h := s.Handler()
	if w := send(t, h, http.MethodPost, "/api/environments/shop/actions", `{"action":"down"}`, nil); w.Code != http.StatusOK {
		t.Fatalf("first: %d", w.Code)
	}
	w := send(t, h, http.MethodPost, "/api/environments/shop/actions", `{"action":"up"}`, nil)
	if w.Code != http.StatusConflict {
		t.Errorf("second: status %d, want 409", w.Code)
	}
	close(r.block)
	waitJobs(t, s, "shop")
	if w := send(t, h, http.MethodPost, "/api/environments/shop/actions", `{"action":"up"}`, nil); w.Code != http.StatusOK {
		t.Errorf("after: status %d", w.Code)
	}
}

func TestRestartStopsAtFirstFailure(t *testing.T) {
	s, r, _ := actionServer(t)
	r.fail = "down"
	send(t, s.Handler(), http.MethodPost, "/api/environments/shop/actions", `{"action":"restart"}`, nil)
	jobs := waitJobs(t, s, "shop")
	if len(r.commands()) != 1 || jobs[0].Error != "boom" {
		t.Errorf("ran %q, job error %q", r.commands(), jobs[0].Error)
	}
}

func TestCancelJob(t *testing.T) {
	s, r, _ := actionServer(t)
	r.block = make(chan struct{})
	h := s.Handler()
	w := send(t, h, http.MethodPost, "/api/environments/shop/actions", `{"action":"up"}`, nil)
	var j Job
	_ = json.Unmarshal(w.Body.Bytes(), &j)
	if w := send(t, h, http.MethodPost, "/api/jobs/"+j.ID+"/cancel", "", nil); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d", w.Code)
	}
	jobs := waitJobs(t, s, "shop")
	if !strings.HasPrefix(jobs[0].Error, "cancelled") {
		t.Errorf("job error %q", jobs[0].Error)
	}
}

func TestJobOutputStream(t *testing.T) {
	s, _, _ := actionServer(t)
	h := s.Handler()
	w := send(t, h, http.MethodPost, "/api/environments/shop/actions", `{"action":"restart"}`, nil)
	var j Job
	_ = json.Unmarshal(w.Body.Bytes(), &j)
	waitJobs(t, s, "shop")
	out := get(t, h, "/api/jobs/"+j.ID+"/output").Body.String()
	for _, want := range []string{"$ envforge down --env shop", "ran up -f", "event: done"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestSpecEditing(t *testing.T) {
	s, _, path := actionServer(t)
	h := s.Handler()

	var f SpecFile
	_ = json.Unmarshal(get(t, h, "/api/environments/shop/spec").Body.Bytes(), &f)
	if f.Content != "name: shop\n" || len(f.Experiments) != 1 || f.Experiments[0].Name != "users-latency" {
		t.Errorf("spec = %+v", f)
	}

	var c checkResult
	_ = json.Unmarshal(send(t, h, http.MethodPost, "/api/environments/shop/spec/check", `{"content":"name: shop\nbad"}`, nil).Body.Bytes(), &c)
	if c.OK || !strings.Contains(c.Error, "image") {
		t.Errorf("check of an invalid spec = %+v", c)
	}
	for body, why := range map[string]string{
		`{"content":"name: shop\nbad"}`: "invalid",
		`{"content":"name: other\n"}`:   "renamed",
	} {
		if w := send(t, h, http.MethodPut, "/api/environments/shop/spec", body, nil); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s save: status %d", why, w.Code)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != "name: shop\n" {
		t.Errorf("file changed by a refused save: %q", data)
	}
	if w := send(t, h, http.MethodPut, "/api/environments/shop/spec", `{"content":"name: shop\n# edited\n"}`, nil); w.Code != http.StatusOK {
		t.Errorf("save: status %d: %s", w.Code, w.Body)
	}
	if data, _ := os.ReadFile(path); string(data) != "name: shop\n# edited\n" {
		t.Errorf("file = %q", data)
	}
	if w := send(t, h, http.MethodPut, "/api/environments/shop/spec", `{"content":"name: shop\n"}`, map[string]string{"X-Envforge": ""}); w.Code != http.StatusForbidden {
		t.Errorf("save without header: status %d", w.Code)
	}
}
