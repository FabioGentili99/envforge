package executor

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	dnetwork "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// fakeDocker is an in-memory stand-in for the Docker daemon. It is safe for
// concurrent use, because the executor starts nodes from several goroutines.
// Methods envforge doesn't use panic through the embedded nil interface.
type fakeDocker struct {
	host.Docker

	mu         sync.Mutex
	networks   []dnetwork.Summary
	containers []container.Summary
	created    map[string]client.ContainerCreateOptions // by container name
	events     []string                                 // "start:<name>", "ready:<name>"

	// Behaviour knobs, keyed by container name.
	failStart map[string]bool
	exitCode  map[string]int                      // container exits right after start
	health    map[string][]container.HealthStatus // successive statuses; the last one repeats
	logs      map[string]string                   // stdout content
	volumes   map[string]map[string]string        // name -> labels
}

func newFake() *fakeDocker {
	return &fakeDocker{
		created:   map[string]client.ContainerCreateOptions{},
		failStart: map[string]bool{},
		exitCode:  map[string]int{},
		health:    map[string][]container.HealthStatus{},
		logs:      map[string]string{},
		volumes:   map[string]map[string]string{},
	}
}

func (f *fakeDocker) ImageInspect(context.Context, string, ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	return client.ImageInspectResult{}, nil // every image is "already present"
}

func (f *fakeDocker) NetworkCreate(_ context.Context, name string, o client.NetworkCreateOptions) (client.NetworkCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := dnetwork.Summary{}
	n.ID, n.Name, n.Labels = "net-"+name, name, o.Labels
	f.networks = append(f.networks, n)
	return client.NetworkCreateResult{ID: n.ID}, nil
}

func (f *fakeDocker) NetworkList(_ context.Context, o client.NetworkListOptions) (client.NetworkListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []dnetwork.Summary
	for _, n := range f.networks {
		if matches(n.Labels, o.Filters) {
			out = append(out, n)
		}
	}
	return client.NetworkListResult{Items: out}, nil
}

func (f *fakeDocker) NetworkRemove(_ context.Context, id string, _ client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.networks = slices.DeleteFunc(f.networks, func(n dnetwork.Summary) bool { return n.ID == id })
	return client.NetworkRemoveResult{}, nil
}

func (f *fakeDocker) ContainerCreate(_ context.Context, o client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created[o.Name] = o
	f.containers = append(f.containers, container.Summary{
		ID: o.Name, Names: []string{"/" + o.Name}, Image: o.Config.Image,
		Labels: o.Config.Labels, State: container.StateCreated,
	})
	return client.ContainerCreateResult{ID: o.Name}, nil
}

func (f *fakeDocker) ContainerStart(_ context.Context, id string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failStart[id] {
		return client.ContainerStartResult{}, errors.New("boom")
	}
	f.events = append(f.events, "start:"+id)
	for i := range f.containers {
		if f.containers[i].ID == id {
			f.containers[i].State = container.StateRunning
		}
	}
	return client.ContainerStartResult{}, nil
}

func (f *fakeDocker) ContainerInspect(_ context.Context, id string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := &container.State{Running: true}
	if code, ok := f.exitCode[id]; ok {
		st = &container.State{ExitCode: code}
	} else if seq := f.health[id]; len(seq) > 0 {
		st.Health = &container.Health{Status: seq[0]}
		if seq[0] == container.Unhealthy {
			st.Health.Log = []*container.HealthcheckResult{{ExitCode: 1, Output: "connection refused\n"}}
		}
		if len(seq) > 1 {
			f.health[id] = seq[1:]
		}
	}
	if st.Running && (st.Health == nil || st.Health.Status == container.Healthy) {
		f.events = append(f.events, "ready:"+id)
	}
	return client.ContainerInspectResult{Container: container.InspectResponse{ID: id, State: st}}, nil
}

func (f *fakeDocker) ContainerList(_ context.Context, o client.ContainerListOptions) (client.ContainerListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []container.Summary
	for _, c := range f.containers {
		if matches(c.Labels, o.Filters) {
			out = append(out, c)
		}
	}
	return client.ContainerListResult{Items: out}, nil
}

func (f *fakeDocker) ContainerRemove(_ context.Context, id string, _ client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers = slices.DeleteFunc(f.containers, func(c container.Summary) bool { return c.ID == id })
	return client.ContainerRemoveResult{}, nil
}

func (f *fakeDocker) ContainerLogs(_ context.Context, id string, _ client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	return io.NopCloser(bytes.NewReader(multiplex(f.logs[id]))), nil
}

// multiplex encodes s as a Docker stdout frame: 8-byte header + payload.
func multiplex(s string) []byte {
	hdr := make([]byte, 8)
	hdr[0] = 1 // stdout
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(s)))
	return append(hdr, s...)
}

// matches implements Docker's "label=key=value" filter semantics (all must match).
func matches(l map[string]string, f client.Filters) bool {
	for kv := range f["label"] {
		k, v, _ := strings.Cut(kv, "=")
		if l[k] != v {
			return false
		}
	}
	return true
}

func (f *fakeDocker) eventIndex(e string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Index(f.events, e)
}

func newExecutor(f *fakeDocker) *Executor {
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
	f := newFake()
	f.health["demo-db"] = []container.HealthStatus{container.Starting, container.Starting, container.Healthy}
	if err := newExecutor(f).Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatalf("Up: %v", err)
	}

	// Every node must start only after all of its dependencies were ready.
	for node, deps := range map[string][]string{"app": {"api", "cache"}, "api": {"db"}} {
		start := f.eventIndex("start:demo-" + node)
		for _, d := range deps {
			if ready := f.eventIndex("ready:demo-" + d); ready < 0 || ready > start {
				t.Errorf("%s started (event %d) before %s was ready (event %d); events: %v", node, start, d, ready, f.events)
			}
		}
	}
	if len(f.networks) != 1 || f.networks[0].Name != "envforge-demo" {
		t.Errorf("networks = %+v, want one named envforge-demo", f.networks)
	}
}

func TestUpContainerConfig(t *testing.T) {
	f := newFake()
	if err := newExecutor(f).Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}

	db := f.created["demo-db"]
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

	api := f.created["demo-api"]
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
	if f.created["demo-cache"].Config.Healthcheck != nil {
		t.Error("cache has no healthcheck in the spec: the image's own must be kept (nil)")
	}
}

func TestUpFailures(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(*fakeDocker)
		timeout time.Duration
		wantErr string
	}{
		{"start error", func(f *fakeDocker) { f.failStart["demo-cache"] = true }, 0, "start node cache"},
		{"unhealthy", func(f *fakeDocker) {
			f.health["demo-db"] = []container.HealthStatus{container.Starting, container.Unhealthy}
		}, 0, "node db is unhealthy: last check exited 1: connection refused"},
		{"exits", func(f *fakeDocker) { f.exitCode["demo-api"] = 3 }, 0, "node api exited with code 3"},
		{"timeout", func(f *fakeDocker) {
			f.health["demo-db"] = []container.HealthStatus{container.Starting}
		}, 50 * time.Millisecond, "not ready within 50ms"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			tt.setup(f)
			ex := newExecutor(f)
			ex.StartTimeout = tt.timeout
			err := ex.Up(context.Background(), mustParse(t, demoSpec))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Up error = %v, want %q", err, tt.wantErr)
			}
			if len(f.containers) != 0 || len(f.networks) != 0 {
				t.Errorf("after rollback: %d containers, %d networks; want none", len(f.containers), len(f.networks))
			}
			if start := f.eventIndex("start:demo-app"); start >= 0 {
				t.Errorf("app must never start when a dependency failed; events: %v", f.events)
			}
		})
	}
}

func TestUpRefusesExistingEnvironment(t *testing.T) {
	f := newFake()
	ex := newExecutor(f)
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("second Up error = %v, want ErrAlreadyExists", err)
	}
}

func TestUpKeepOnFailure(t *testing.T) {
	f := newFake()
	f.failStart["demo-cache"] = true
	ex := newExecutor(f)
	ex.KeepOnFailure = true
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); err == nil {
		t.Fatal("expected error")
	}
	if len(f.containers) != 4 {
		t.Errorf("containers = %d, want 4 kept for debugging", len(f.containers))
	}
}

func TestDownOnlyTouchesItsEnvironment(t *testing.T) {
	f := newFake()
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
	if st, _ := ex.Status(context.Background(), "other"); len(st) != 4 || len(f.networks) != 1 {
		t.Errorf("other env damaged: %d nodes, %d networks", len(st), len(f.networks))
	}
	if st, _ := ex.Status(context.Background(), "demo"); len(st) != 0 {
		t.Errorf("demo still has %d nodes", len(st))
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
	f := newFake()
	ex := newExecutor(f)
	if err := ex.Up(context.Background(), mustParse(t, demoSpec)); err != nil {
		t.Fatal(err)
	}
	f.logs["demo-db"] = "ready to accept connections\nlast line without newline"
	f.logs["demo-api"] = "listening on :80\n"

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

func (f *fakeDocker) VolumeCreate(_ context.Context, o client.VolumeCreateOptions) (client.VolumeCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.volumes[o.Name] = o.Labels
	return client.VolumeCreateResult{}, nil
}

func (f *fakeDocker) VolumeList(_ context.Context, o client.VolumeListOptions) (client.VolumeListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var res client.VolumeListResult
	for name, l := range f.volumes {
		if matches(l, o.Filters) {
			v := volume.Volume{Name: name, Labels: l}
			res.Items = append(res.Items, v)
		}
	}
	return res, nil
}

func (f *fakeDocker) VolumeRemove(_ context.Context, name string, _ client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.volumes, name)
	return client.VolumeRemoveResult{}, nil
}

func (f *fakeDocker) volumeNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := slices.Collect(maps.Keys(f.volumes))
	slices.Sort(names)
	return names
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
	f := newFake()
	ex := newExecutor(f)
	ctx := context.Background()
	if err := ex.Up(ctx, mustParse(t, volumeSpec)); err != nil {
		t.Fatal(err)
	}
	if got := f.volumeNames(); !slices.Equal(got, []string{"vol-archive", "vol-pgdata"}) {
		t.Fatalf("volumes = %v, want [vol-archive vol-pgdata] (shared volume created once)", got)
	}

	m := f.created["vol-db"].HostConfig.Mounts
	if len(m) != 2 || m[0].Type != mount.TypeVolume || m[0].Source != "vol-pgdata" ||
		m[1].Type != mount.TypeBind || m[1].Source != "/srv/init" || !m[1].ReadOnly {
		t.Errorf("db mounts = %+v", m)
	}

	if err := ex.Down(ctx, "vol", DownOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.volumeNames(); len(got) != 2 {
		t.Errorf("plain down must keep volumes, got %v", got)
	}
	if err := ex.Up(ctx, mustParse(t, volumeSpec)); err != nil { // reuses existing volumes
		t.Fatal(err)
	}
	if err := ex.Down(ctx, "vol", DownOptions{RemoveVolumes: true}); err != nil {
		t.Fatal(err)
	}
	if got := f.volumeNames(); len(got) != 0 {
		t.Errorf("down --volumes must delete volumes, got %v", got)
	}
}

func TestRollbackRemovesOnlyNewVolumes(t *testing.T) {
	f := newFake()
	f.volumes["vol-pgdata"] = labels.ForEnv("vol") // pre-existing, holds user data
	f.failStart["vol-backup"] = true
	if err := newExecutor(f).Up(context.Background(), mustParse(t, volumeSpec)); err == nil {
		t.Fatal("expected error")
	}
	if got := f.volumeNames(); !slices.Equal(got, []string{"vol-pgdata"}) {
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
	f := newFake()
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
	if img := f.created["etl-processor"].Config.Image; img != "envforge/etl-processor:latest" {
		t.Errorf("processor runs %q, want the built image", img)
	}
	if img := f.created["etl-db"].Config.Image; img != "postgres:17-alpine" {
		t.Errorf("db runs %q", img)
	}
}

func TestUpBuildFailureCreatesNothing(t *testing.T) {
	f := newFake()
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
	if len(f.created) != 0 || len(f.networks) != 0 {
		t.Errorf("a failed build must not create anything: %d containers, %d networks", len(f.created), len(f.networks))
	}
}
