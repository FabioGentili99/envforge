package executor

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	dnetwork "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// fakeDocker is an in-memory stand-in for the Docker daemon.
// Methods envforge doesn't use panic through the embedded nil interface.
type fakeDocker struct {
	host.Docker

	networks   []dnetwork.Summary
	containers []container.Summary
	created    []client.ContainerCreateOptions
	started    []string
	failStart  string // container name whose start fails
}

func (f *fakeDocker) ImageInspect(context.Context, string, ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	return client.ImageInspectResult{}, nil // every image is "already present"
}

func (f *fakeDocker) NetworkCreate(_ context.Context, name string, o client.NetworkCreateOptions) (client.NetworkCreateResult, error) {
	n := dnetwork.Summary{}
	n.ID, n.Name, n.Labels = "net-"+name, name, o.Labels
	f.networks = append(f.networks, n)
	return client.NetworkCreateResult{ID: n.ID}, nil
}

func (f *fakeDocker) NetworkList(_ context.Context, o client.NetworkListOptions) (client.NetworkListResult, error) {
	var out []dnetwork.Summary
	for _, n := range f.networks {
		if matches(n.Labels, o.Filters) {
			out = append(out, n)
		}
	}
	return client.NetworkListResult{Items: out}, nil
}

func (f *fakeDocker) NetworkRemove(_ context.Context, id string, _ client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	f.networks = slices.DeleteFunc(f.networks, func(n dnetwork.Summary) bool { return n.ID == id })
	return client.NetworkRemoveResult{}, nil
}

func (f *fakeDocker) ContainerCreate(_ context.Context, o client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	f.created = append(f.created, o)
	f.containers = append(f.containers, container.Summary{
		ID: o.Name, Names: []string{"/" + o.Name}, Image: o.Config.Image,
		Labels: o.Config.Labels, State: container.StateCreated,
	})
	return client.ContainerCreateResult{ID: o.Name}, nil
}

func (f *fakeDocker) ContainerStart(_ context.Context, id string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	if id == f.failStart {
		return client.ContainerStartResult{}, errors.New("boom")
	}
	f.started = append(f.started, id)
	return client.ContainerStartResult{}, nil
}

func (f *fakeDocker) ContainerList(_ context.Context, o client.ContainerListOptions) (client.ContainerListResult, error) {
	var out []container.Summary
	for _, c := range f.containers {
		if matches(c.Labels, o.Filters) {
			out = append(out, c)
		}
	}
	return client.ContainerListResult{Items: out}, nil
}

func (f *fakeDocker) ContainerRemove(_ context.Context, id string, _ client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.containers = slices.DeleteFunc(f.containers, func(c container.Summary) bool { return c.ID == id })
	return client.ContainerRemoveResult{}, nil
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

func testSpec() *spec.Spec {
	return &spec.Spec{
		APIVersion: spec.APIVersion,
		Name:       "demo",
		Nodes: []spec.Node{
			{Name: "server", Image: "nginx:1.27-alpine", Resources: spec.Resources{CPUs: 0.5, Memory: "64Mi"}},
			{Name: "client", Image: "alpine:3.20", Command: []string{"sleep", "60"}, Env: map[string]string{"B": "2", "A": "1"}},
		},
	}
}

func TestUpCreatesNetworkAndNodes(t *testing.T) {
	f := &fakeDocker{}
	ex := &Executor{Docker: f, Out: &bytes.Buffer{}}
	if err := ex.Up(context.Background(), testSpec()); err != nil {
		t.Fatalf("Up: %v", err)
	}

	if len(f.networks) != 1 || f.networks[0].Name != "envforge-demo" {
		t.Fatalf("networks = %+v, want one named envforge-demo", f.networks)
	}
	if want := []string{"demo-server", "demo-client"}; !slices.Equal(f.started, want) {
		t.Errorf("started = %v, want %v (declaration order)", f.started, want)
	}

	server := f.created[0]
	if got := server.NetworkingConfig.EndpointsConfig["envforge-demo"].Aliases; !slices.Equal(got, []string{"server"}) {
		t.Errorf("server DNS aliases = %v, want [server]", got)
	}
	if server.Config.Labels[labels.Env] != "demo" || server.Config.Labels[labels.Node] != "server" {
		t.Errorf("server labels = %v", server.Config.Labels)
	}
	if r := server.HostConfig.Resources; r.NanoCPUs != 500_000_000 || r.Memory != 64<<20 {
		t.Errorf("server resources = %+v, want 0.5 CPU / 64Mi", r)
	}
	if got := f.created[1].Config.Env; !slices.Equal(got, []string{"A=1", "B=2"}) {
		t.Errorf("client env = %v, want sorted [A=1 B=2]", got)
	}
}

func TestUpRefusesExistingEnvironment(t *testing.T) {
	f := &fakeDocker{}
	ex := &Executor{Docker: f, Out: &bytes.Buffer{}}
	if err := ex.Up(context.Background(), testSpec()); err != nil {
		t.Fatal(err)
	}
	if err := ex.Up(context.Background(), testSpec()); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("second Up error = %v, want ErrAlreadyExists", err)
	}
}

func TestUpRollsBackOnFailure(t *testing.T) {
	f := &fakeDocker{failStart: "demo-client"}
	ex := &Executor{Docker: f, Out: &bytes.Buffer{}}
	err := ex.Up(context.Background(), testSpec())
	if err == nil || !strings.Contains(err.Error(), "start node client") {
		t.Fatalf("Up error = %v, want start failure", err)
	}
	if len(f.containers) != 0 || len(f.networks) != 0 {
		t.Errorf("after rollback: %d containers, %d networks; want none", len(f.containers), len(f.networks))
	}
}

func TestUpKeepOnFailure(t *testing.T) {
	f := &fakeDocker{failStart: "demo-client"}
	ex := &Executor{Docker: f, Out: &bytes.Buffer{}, KeepOnFailure: true}
	if err := ex.Up(context.Background(), testSpec()); err == nil {
		t.Fatal("expected error")
	}
	if len(f.containers) != 2 {
		t.Errorf("containers = %d, want 2 kept for debugging", len(f.containers))
	}
}

func TestDownOnlyTouchesItsEnvironment(t *testing.T) {
	f := &fakeDocker{}
	ex := &Executor{Docker: f, Out: &bytes.Buffer{}}
	other := testSpec()
	other.Name = "other"
	for _, s := range []*spec.Spec{testSpec(), other} {
		if err := ex.Up(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	if err := ex.Down(context.Background(), "demo"); err != nil {
		t.Fatalf("Down: %v", err)
	}
	st, _ := ex.Status(context.Background(), "other")
	if len(st) != 2 || len(f.networks) != 1 {
		t.Errorf("other env damaged: %d nodes, %d networks", len(st), len(f.networks))
	}
	if st, _ := ex.Status(context.Background(), "demo"); len(st) != 0 {
		t.Errorf("demo still has %d nodes", len(st))
	}
}
