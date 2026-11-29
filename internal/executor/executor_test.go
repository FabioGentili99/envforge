package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/dockertest"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/spec"
)

func newExecutor(f *dockertest.Fake) *Executor {
	return &Executor{Docker: f, Out: &bytes.Buffer{}, PollInterval: time.Millisecond}
}

func mustParse(t *testing.T, y string) *spec.Spec {
	t.Helper()
	s, err := spec.Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const demoSpec = `
apiVersion: envforge/v1
name: demo
nodes:
  - name: app
    image: app:1
    dependsOn: [api, cache]
  - name: api
    image: api:1
    dependsOn: [db]
    ports: ["8080:80", "127.0.0.1:9090:9090/udp"]
    env: { B: "2", A: "1" }
  - name: db
    image: postgres:17-alpine
    resources: { cpus: 0.5, memory: 64Mi }
    healthcheck: { cmd: pg_isready -h localhost, interval: 1s }
  - name: cache
    image: redis:7-alpine
`

func TestUpStartsInDependencyOrder(t *testing.T) {
	f := dockertest.New()
	f.Health["demo-db"] = []container.HealthStatus{container.Starting, container.Starting, container.Healthy}
	if err := newExecutor(f).Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatalf("Up: %v", err)
	}

	// Every node must start only after all of its dependencies were ready.
	for node, deps := range map[string][]string{"app": {"api", "cache"}, "api": {"db"}} {
		start := f.EventIndex("start:demo-" + node)
		for _, d := range deps {
			if ready := f.EventIndex("ready:demo-" + d); ready < 0 || ready > start {
				t.Errorf("%s started (event %d) before %s was ready (event %d); events: %v", node, start, d, ready, f.Events)
			}
		}
	}
	if len(f.Networks) != 1 || f.Networks[0].Name != "envforge-demo" {
		t.Errorf("networks = %+v, want one named envforge-demo", f.Networks)
	}
}

func TestUpContainerConfig(t *testing.T) {
	f := dockertest.New()
	if err := newExecutor(f).Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}

	db := f.Created["demo-db"]
	if got := db.NetworkingConfig.EndpointsConfig["envforge-demo"].Aliases; !slices.Equal(got, []string{"db"}) {
		t.Errorf("db DNS aliases = %v, want [db]", got)
	}
	if db.Config.Labels[labels.Env] != "demo" || db.Config.Labels[labels.Node] != "db" {
		t.Errorf("db labels = %v", db.Config.Labels)
	}
	if r := db.HostConfig.Resources; r.NanoCPUs != 500_000_000 || r.Memory != 64<<20 {
		t.Errorf("db resources = %+v, want 0.5 CPU / 64Mi", r)
	}
	hc := db.Config.Healthcheck
	if hc == nil || !slices.Equal(hc.Test, []string{"CMD-SHELL", "pg_isready -h localhost"}) || hc.Interval != time.Second || hc.Retries != spec.DefaultHealthRetries {
		t.Errorf("db healthcheck = %+v", hc)
	}

	api := f.Created["demo-api"]
	if got := api.Config.Env; !slices.Equal(got, []string{"A=1", "B=2"}) {
		t.Errorf("api env = %v, want sorted [A=1 B=2]", got)
	}
	if len(api.Config.ExposedPorts) != 2 || len(api.HostConfig.PortBindings) != 2 {
		t.Fatalf("api ports: exposed=%v bindings=%v", api.Config.ExposedPorts, api.HostConfig.PortBindings)
	}
	for port, b := range api.HostConfig.PortBindings {
		switch port.String() {
		case "80/tcp":
			if b[0].HostPort != "8080" || b[0].HostIP.IsValid() {
				t.Errorf("80/tcp binding = %+v", b)
			}
		case "9090/udp":
			if b[0].HostPort != "9090" || b[0].HostIP.String() != "127.0.0.1" {
				t.Errorf("9090/udp binding = %+v", b)
			}
		default:
			t.Errorf("unexpected port %s", port)
		}
	}
	if f.Created["demo-cache"].Config.Healthcheck != nil {
		t.Error("cache has no healthcheck in the spec: the image's own must be kept (nil)")
	}
}

func TestUpFailures(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(*dockertest.Fake)
		timeout time.Duration
		wantErr string
	}{
		{"start error", func(f *dockertest.Fake) { f.FailStart["demo-cache"] = true }, 0, "start node cache"},
		{"unhealthy", func(f *dockertest.Fake) {
			f.Health["demo-db"] = []container.HealthStatus{container.Starting, container.Unhealthy}
		}, 0, "node db is unhealthy: last check exited 1: connection refused"},
		{"exits", func(f *dockertest.Fake) { f.ExitCode["demo-api"] = 3 }, 0, "node api exited with code 3"},
		// The container is removed by the rollback: its last words must be in the error.
		{"exits with logs", func(f *dockertest.Fake) {
			f.ExitCode["demo-api"] = 3
			f.Logs["demo-api"] = "starting\nFATAL: cannot open /config.yaml\n"
		}, 0, "exited with code 3 before becoming ready\n  last log lines:\n    starting\n    FATAL: cannot open /config.yaml"},
		{"timeout", func(f *dockertest.Fake) {
			f.Health["demo-db"] = []container.HealthStatus{container.Starting}
		}, 50 * time.Millisecond, "not ready within 50ms"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := dockertest.New()
			tt.setup(f)
			ex := newExecutor(f)
			ex.StartTimeout = tt.timeout
			err := ex.Up(context.Background(), mustParse(t, demoSpec))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Up error = %v, want %q", err, tt.wantErr)
			}
			if len(f.Containers) != 0 || len(f.Networks) != 0 {
				t.Errorf("after rollback: %d containers, %d networks; want none", len(f.Containers), len(f.Networks))
			}
			if start := f.EventIndex("start:demo-app"); start >= 0 {
				t.Errorf("app must never start when a dependency failed; events: %v", f.Events)
			}
		})
	}
}

func TestUpRefusesExistingEnvironment(t *testing.T) {
	f := dockertest.New()
	ex := newExecutor(f)
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("second Up error = %v, want ErrAlreadyExists", err)
	}
}

func TestUpKeepOnFailure(t *testing.T) {
	f := dockertest.New()
	f.FailStart["demo-cache"] = true
	ex := newExecutor(f)
	ex.KeepOnFailure = true
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); err == nil {
		t.Fatal("expected error")
	}
	if len(f.Containers) != 4 {
		t.Errorf("containers = %d, want 4 kept for debugging", len(f.Containers))
	}
}

func TestDownOnlyTouchesItsEnvironment(t *testing.T) {
	f := dockertest.New()
	ex := newExecutor(f)
	other := mustParse(t, strings.Replace(demoSpec, "name: demo", "name: other", 1))
	// Different host ports would be needed on a real host; the fake doesn't care.
	for _, s := range []*spec.Spec{mustParse(t, demoSpec), other} {
		if err := ex.Up(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if err := ex.Down(context.Background(), "demo", DownOptions{}); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if st, _ := ex.Status(context.Background(), "other"); len(st) != 4 || len(f.Networks) != 1 {
		t.Errorf("other env damaged: %d nodes, %d networks", len(st), len(f.Networks))
	}
	if st, _ := ex.Status(context.Background(), "demo"); len(st) != 0 {
		t.Errorf("demo still has %d nodes", len(st))
	}
	// Running nodes get SIGTERM first, so they can shut down cleanly.
	for _, n := range []string{"demo-db", "demo-api"} {
		if f.EventIndex("stop:"+n) < 0 {
			t.Errorf("%s was not stopped gracefully before removal; events: %v", n, f.Events)
		}
	}
}

// Dependents stop before their dependencies: app (depends on api and cache)
// before api, api before db. Read from labels only: Down has no spec.
func TestDownStopsInReverseDependencyOrder(t *testing.T) {
	f := dockertest.New()
	ex := newExecutor(f)
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}
	if got := f.Created["demo-app"].Config.Labels[labels.DependsOn]; got == "" {
		t.Fatalf("app has no %s label", labels.DependsOn)
	}
	if err := ex.Down(context.Background(), "demo", DownOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"demo-app", "demo-api"}, {"demo-api", "demo-db"}, {"demo-app", "demo-cache"}} {
		first, then := f.EventIndex("stop:"+pair[0]), f.EventIndex("stop:"+pair[1])
		if first < 0 || then < 0 || first > then {
			t.Errorf("%s must stop before %s; events: %v", pair[0], pair[1], f.Events)
		}
	}
}

// A chaos helper belongs to the environment but is not a node: status and
// overview ignore it, and down stops it first (which reverts its fault).
func TestChaosHelpersAreNotNodes(t *testing.T) {
	f := dockertest.New()
	ex := newExecutor(f)
	ctx := context.Background()
	if err := ex.Up(ctx, mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}
	helper := map[string]string{labels.Managed: "true", labels.Env: "demo", labels.Chaos: "latency", labels.ChaosTarget: "db"}
	f.Containers = append(f.Containers, container.Summary{ID: "demo-chaos-latency-db", Labels: helper, State: container.StateRunning})

	if st, _ := ex.Status(ctx, "demo"); len(st) != 4 {
		t.Errorf("status lists %d nodes, want 4 (no helper)", len(st))
	}
	if live, _ := ex.Overview(ctx); len(live["demo"].Nodes) != 4 {
		t.Errorf("overview counts %d nodes, want 4", len(live["demo"].Nodes))
	}
	if err := ex.Down(ctx, "demo", DownOptions{}); err != nil {
		t.Fatal(err)
	}
	stopHelper, stopDB := f.EventIndex("stop:demo-chaos-latency-db"), f.EventIndex("stop:demo-db")
	if stopHelper < 0 || stopHelper > stopDB {
		t.Errorf("the helper must be stopped before the nodes; events: %v", f.Events)
	}
	if len(f.Containers) != 0 {
		t.Errorf("containers left: %v", f.Containers)
	}
}

func TestStopWavesWithoutLabelsStopsTogether(t *testing.T) {
	ctrs := []container.Summary{
		{Labels: labels.ForNode("old", "a")},
		{Labels: labels.ForNode("old", "b")},
	}
	if w := stopWaves(ctrs); len(w) != 1 || len(w[0]) != 2 {
		t.Errorf("waves = %v, want one wave with both nodes", w)
	}
}

// A failed up is rolled back quickly: no graceful stop.
func TestRollbackKillsWithoutGracefulStop(t *testing.T) {
	f := dockertest.New()
	f.ExitCode["demo-api"] = 3
	if err := newExecutor(f).Up(context.Background(), mustParse(t, demoSpec)); err == nil {
		t.Fatal("Up should fail")
	}
	for _, e := range f.Events {
		if strings.HasPrefix(e, "stop:") {
			t.Errorf("rollback stopped %s gracefully; it must kill", e)
		}
	}
}

func TestHealthFromSummary(t *testing.T) {
	tests := []struct {
		c    container.Summary
		want string
	}{
		{container.Summary{Health: &container.HealthSummary{Status: container.Healthy}}, "healthy"},
		{container.Summary{Status: "Up 3 seconds (healthy)"}, "healthy"},
		{container.Summary{Status: "Up 1 second (health: starting)"}, "starting"},
		{container.Summary{Status: "Up 2 minutes (unhealthy)"}, "unhealthy"},
		{container.Summary{Status: "Up 2 minutes"}, ""},
	}
	for _, tt := range tests {
		if got := health(tt.c); got != tt.want {
			t.Errorf("health(%q) = %q, want %q", tt.c.Status, got, tt.want)
		}
	}
}

func TestLogs(t *testing.T) {
	f := dockertest.New()
	ex := newExecutor(f)
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}
	f.Logs["demo-db"] = "ready to accept connections\nlast line without newline"
	f.Logs["demo-api"] = "listening on :80\n"

	var buf bytes.Buffer
	if err := ex.Logs(context.Background(), "demo", LogsOptions{Nodes: []string{"db", "api"}}, &buf); err != nil {
		t.Fatal(err)
	}
	want := "api | listening on :80\n" +
		"db  | ready to accept connections\n" +
		"db  | last line without newline\n"
	if buf.String() != want {
		t.Errorf("logs =\n%s\nwant\n%s", buf.String(), want)
	}

	buf.Reset()
	if err := ex.Logs(context.Background(), "demo", LogsOptions{Nodes: []string{"api"}}, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "listening on :80\n" {
		t.Errorf("single-node logs must not be prefixed, got %q", buf.String())
	}

	if err := ex.Logs(context.Background(), "demo", LogsOptions{Nodes: []string{"ghost"}}, &buf); err == nil ||
		!strings.Contains(err.Error(), `unknown node "ghost" (nodes: api, app, cache, db)`) {
		t.Errorf("error = %v, want unknown node", err)
	}
}

const volumeSpec = `
apiVersion: envforge/v1
name: vol
nodes:
  - name: db
    image: postgres:17-alpine
    volumes: ["pgdata:/var/lib/postgresql/data", "/srv/init:/docker-entrypoint-initdb.d:ro"]
  - name: backup
    image: alpine
    volumes: ["pgdata:/backup:ro", "archive:/archive"]
`

func TestVolumesLifecycle(t *testing.T) {
	f := dockertest.New()
	ex := newExecutor(f)
	ctx := context.Background()
	if err := ex.Up(ctx, mustParse(t, volumeSpec)); err != nil {
		t.Fatal(err)
	}
	if got := f.VolumeNames(); !slices.Equal(got, []string{"vol-archive", "vol-pgdata"}) {
		t.Fatalf("volumes = %v, want [vol-archive vol-pgdata] (shared volume created once)", got)
	}

	m := f.Created["vol-db"].HostConfig.Mounts
	if len(m) != 2 || m[0].Type != mount.TypeVolume || m[0].Source != "vol-pgdata" ||
		m[1].Type != mount.TypeBind || m[1].Source != "/srv/init" || !m[1].ReadOnly {
		t.Errorf("db mounts = %+v", m)
	}

	if err := ex.Down(ctx, "vol", DownOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.VolumeNames(); len(got) != 2 {
		t.Errorf("plain down must keep volumes, got %v", got)
	}
	if err := ex.Up(ctx, mustParse(t, volumeSpec)); err != nil { // reuses existing volumes
		t.Fatal(err)
	}
	if err := ex.Down(ctx, "vol", DownOptions{RemoveVolumes: true}); err != nil {
		t.Fatal(err)
	}
	if got := f.VolumeNames(); len(got) != 0 {
		t.Errorf("down --volumes must delete volumes, got %v", got)
	}
}

func TestRollbackRemovesOnlyNewVolumes(t *testing.T) {
	f := dockertest.New()
	f.Volumes["vol-pgdata"] = labels.ForEnv("vol") // pre-existing, holds user data
	f.FailStart["vol-backup"] = true
	if err := newExecutor(f).Up(context.Background(), mustParse(t, volumeSpec)); err == nil {
		t.Fatal("expected error")
	}
	if got := f.VolumeNames(); !slices.Equal(got, []string{"vol-pgdata"}) {
		t.Errorf("after rollback volumes = %v, want only the pre-existing vol-pgdata", got)
	}
}

// fakeBuilder records build requests and can fail a given tag.
type fakeBuilder struct {
	mu       sync.Mutex
	requests []build.Request
	failTag  string
}

func (b *fakeBuilder) Build(_ context.Context, r build.Request, out io.Writer) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests = append(b.requests, r)
	for i := range 50 {
		fmt.Fprintf(out, "#%d step\n", i)
	}
	if r.Tag == b.failTag {
		fmt.Fprintln(out, "ERROR: failed to solve: go.mod not found")
		return errors.New("docker buildx build exited with code 1")
	}
	return nil
}

const buildSpec = `
apiVersion: envforge/v1
name: etl
nodes:
  - name: processor
    build:
      git: https://github.com/u/pipeline
      ref: v1
      dir: processor
      args: { GO_VERSION: "1.27" }
  - name: source
    build: { path: ./source }
  - name: db
    image: postgres:17-alpine
`

func TestUpBuildsImages(t *testing.T) {
	f := dockertest.New()
	b := &fakeBuilder{}
	ex := newExecutor(f)
	ex.Builder = b
	if err := ex.Up(context.Background(), mustParse(t, buildSpec)); err != nil {
		t.Fatal(err)
	}
	if len(b.requests) != 2 {
		t.Fatalf("builds = %d, want 2 (image nodes are pulled, not built)", len(b.requests))
	}
	var git build.Request
	for _, r := range b.requests {
		if r.GitURL != "" {
			git = r
		}
	}
	if git.Tag != "envforge/etl-processor:latest" || git.Ref != "v1" || git.Dir != "processor" ||
		git.Args["GO_VERSION"] != "1.27" || git.Labels[labels.Node] != "processor" {
		t.Errorf("git build request = %+v", git)
	}
	if img := f.Created["etl-processor"].Config.Image; img != "envforge/etl-processor:latest" {
		t.Errorf("processor runs %q, want the built image", img)
	}
	if img := f.Created["etl-db"].Config.Image; img != "postgres:17-alpine" {
		t.Errorf("db runs %q", img)
	}
}

func TestUpBuildFailureCreatesNothing(t *testing.T) {
	f := dockertest.New()
	ex := newExecutor(f)
	ex.Builder = &fakeBuilder{failTag: "envforge/etl-source:latest"}
	err := ex.Up(context.Background(), mustParse(t, buildSpec))
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "build node source") || !strings.Contains(msg, "go.mod not found") {
		t.Errorf("error should name the node and include the build output tail:\n%s", msg)
	}
	if strings.Contains(msg, "#5 step") {
		t.Errorf("error should include only the last %d lines of output", buildLogTailLines)
	}
	if len(f.Created) != 0 || len(f.Networks) != 0 {
		t.Errorf("a failed build must not create anything: %d containers, %d networks", len(f.Created), len(f.Networks))
	}
}
