package doctor

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	dnetwork "github.com/moby/moby/api/types/network"

	"github.com/FabioGentili99/envforge/internal/dockertest"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/state"
)

func setup(t *testing.T) (*Doctor, *dockertest.Fake, *state.Store) {
	t.Helper()
	st, err := state.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := dockertest.New()
	d := &Doctor{Docker: f, State: st, CheckTools: func(context.Context) []Finding { return nil }}
	return d, f, st
}

// addNode simulates a container of an environment.
func addNode(f *dockertest.Fake, env, node string, s container.ContainerState) {
	f.Containers = append(f.Containers, container.Summary{ID: env + "-" + node, Labels: labels.ForNode(env, node), State: s})
}

func addNetwork(f *dockertest.Fake, env string) {
	n := dnetwork.Summary{}
	n.ID, n.Name, n.Labels = "net-"+env, "envforge-"+env, labels.ForEnv(env)
	f.Networks = append(f.Networks, n)
}

// find returns the finding about env whose message contains substr.
func find(t *testing.T, fs []Finding, subject, substr string) Finding {
	t.Helper()
	for _, f := range fs {
		if f.Subject == subject && strings.Contains(f.Message, substr) {
			return f
		}
	}
	var all []string
	for _, f := range fs {
		all = append(all, f.Subject+": "+f.Message)
	}
	t.Fatalf("no finding for %s containing %q in:\n%s", subject, substr, strings.Join(all, "\n"))
	return Finding{}
}

func TestHealthyEnvironment(t *testing.T) {
	d, f, st := setup(t)
	must(t, st.UpStarted("etl", "", nil, []string{"db", "api"}))
	must(t, st.UpFinished("etl", time.Second, nil))
	addNode(f, "etl", "db", container.StateRunning)
	addNode(f, "etl", "api", container.StateRunning)
	addNetwork(f, "etl")

	fs, err := d.Run(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := find(t, fs, "env etl", "up, 2/2 nodes running"); got.Level != OK {
		t.Errorf("level = %v, want OK", got.Level)
	}
	for _, x := range fs {
		if x.Level >= Warn {
			t.Errorf("unexpected problem: %+v", x)
		}
	}
}

func TestDegradedEnvironmentIsReportedNotFixed(t *testing.T) {
	d, f, st := setup(t)
	must(t, st.UpStarted("etl", "", nil, []string{"db", "api"}))
	must(t, st.UpFinished("etl", time.Second, nil))
	addNode(f, "etl", "db", container.StateRunning)
	addNode(f, "etl", "api", container.StateExited)

	fs, _ := d.Run(context.Background(), Options{Fix: true})
	got := find(t, fs, "env etl", "1/2 nodes running; not running: api (exited)")
	if got.Level != Warn || got.Fix != nil {
		t.Errorf("finding = %+v, want an unfixable warning", got)
	}
	if len(f.Containers) != 2 {
		t.Error("doctor must not touch a degraded environment")
	}
}

func TestMissingContainerIsDetected(t *testing.T) {
	d, f, st := setup(t)
	must(t, st.UpStarted("etl", "", nil, []string{"db", "api"}))
	must(t, st.UpFinished("etl", time.Second, nil))
	addNode(f, "etl", "db", container.StateRunning) // "api" was removed with docker rm

	fs, _ := d.Run(context.Background(), Options{})
	find(t, fs, "env etl", "1/2 nodes running; not running: api (container missing)")
}

func TestAdoptsUnknownEnvironment(t *testing.T) {
	d, f, st := setup(t)
	addNode(f, "ghost", "web", container.StateRunning)

	fs, _ := d.Run(context.Background(), Options{})
	find(t, fs, "env ghost", "no record")
	if _, ok, _ := st.Get("ghost"); ok {
		t.Fatal("without --fix nothing may change")
	}

	fs, _ = d.Run(context.Background(), Options{Fix: true})
	if got := find(t, fs, "env ghost", "no record"); got.Outcome != "fixed" {
		t.Errorf("outcome = %q", got.Outcome)
	}
	if e, ok, _ := st.Get("ghost"); !ok || e.Status != state.StatusUp {
		t.Errorf("ghost not adopted: %+v", e)
	}
	if len(f.Containers) != 1 {
		t.Error("adopting must never delete containers")
	}
}

func TestRemovesLeftoversAfterDownOrFailedUp(t *testing.T) {
	d, f, st := setup(t)
	must(t, st.UpStarted("old", "", nil, []string{"db"}))
	must(t, st.UpFinished("old", time.Second, context.DeadlineExceeded)) // failed, kept for debugging
	addNode(f, "old", "db", container.StateExited)
	addNetwork(f, "old")

	fs, _ := d.Run(context.Background(), Options{Fix: true})
	if got := find(t, fs, "env old", "leftover container"); got.Outcome != "fixed" {
		t.Errorf("outcome = %q", got.Outcome)
	}
	if len(f.Containers) != 0 || len(f.Networks) != 0 {
		t.Errorf("leftovers remain: %d containers, %d networks", len(f.Containers), len(f.Networks))
	}
	if e, _, _ := st.Get("old"); e.Status != state.StatusDown {
		t.Errorf("status = %q, want down", e.Status)
	}
}

func TestStaleUpRecordAndOrphanNetwork(t *testing.T) {
	d, f, st := setup(t)
	must(t, st.UpStarted("gone", "", nil, []string{"web"}))
	must(t, st.UpFinished("gone", time.Second, nil)) // containers removed by hand afterwards
	addNetwork(f, "gone")

	fs, _ := d.Run(context.Background(), Options{Fix: true})
	find(t, fs, "env gone", "recorded as up, but no containers")
	find(t, fs, "env gone", "orphan network")
	if e, _, _ := st.Get("gone"); e.Status != state.StatusDown {
		t.Errorf("status = %q, want down", e.Status)
	}
	if len(f.Networks) != 0 {
		t.Error("orphan network not removed")
	}
}

func TestVolumesAndImagesNeedExplicitFlags(t *testing.T) {
	d, f, st := setup(t)
	must(t, st.Down("demo", 0))
	f.Volumes["demo-pgdata"] = labels.ForEnv("demo")
	f.Images = []image.Summary{{ID: "sha256:abc", Labels: labels.ForNode("demo", "api"), Size: 3 << 20}}

	fs, _ := d.Run(context.Background(), Options{Fix: true})
	vol := find(t, fs, "env demo", "1 kept volume(s) with data: demo-pgdata")
	img := find(t, fs, "env demo", "1 built image(s), 3.0 MiB")
	if vol.Outcome != "" || img.Outcome != "" || len(f.Volumes) != 1 || len(f.Images) != 1 {
		t.Fatal("--fix alone must not delete data (volumes, images)")
	}

	if _, err := d.Run(context.Background(), Options{Fix: true, Volumes: true, Images: true}); err != nil {
		t.Fatal(err)
	}
	if len(f.Volumes) != 0 || len(f.Images) != 0 {
		t.Errorf("volumes=%v images=%v, want both removed", f.VolumeNames(), f.Images)
	}
}

func TestOldEngineInfo(t *testing.T) {
	d, f, _ := setup(t)
	f.APIVersion = "1.44"
	fs, _ := d.Run(context.Background(), Options{})
	find(t, fs, "docker", "older than 1.52")

	f.APIVersion = "1.52"
	fs, _ = d.Run(context.Background(), Options{})
	for _, x := range fs {
		if strings.Contains(x.Message, "older than") {
			t.Error("API 1.52 must not be reported as old")
		}
	}
}

// must fails the test on a setup error.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
