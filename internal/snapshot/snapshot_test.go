package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"github.com/FabioGentili99/envforge/internal/dockertest"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
)

func manager(t *testing.T, local *dockertest.Fake) *Manager {
	t.Helper()
	return &Manager{Docker: local, Dir: filepath.Join(t.TempDir(), "snapshots"),
		Now: func() time.Time { return time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC) }}
}

func TestSaveAndRestore(t *testing.T) {
	f := dockertest.New()
	f.Volumes["etl-warehouse-data"] = labels.ForEnv("etl")
	f.VolumeData["etl-warehouse-data"] = []byte("data/PG_VERSION\x0017")
	f.Containers = append(f.Containers, container.Summary{ID: "etl-warehouse", Labels: labels.ForNode("etl", "warehouse"), State: container.StateRunning})
	m := manager(t, f)

	snap, err := m.Save(context.Background(), "etl", "before-test", "/specs/etl.yaml", []byte("name: etl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Volumes) != 1 || snap.Volumes[0].Host != "local" || snap.Volumes[0].Bytes == 0 || snap.SpecHash == "" {
		t.Fatalf("snapshot = %+v", snap)
	}
	// Crash-consistent: the running node was paused, and unpaused afterwards.
	if f.EventIndex("pause:etl-warehouse") < 0 || f.EventIndex("unpause:etl-warehouse") < f.EventIndex("pause:etl-warehouse") {
		t.Errorf("events = %v", f.Events)
	}
	if len(f.Containers) != 1 {
		t.Errorf("the helper container must be removed: %v", f.Containers)
	}
	if _, err := m.Save(context.Background(), "etl", "before-test", "", nil); err == nil {
		t.Error("saving over an existing snapshot must be refused")
	}

	// Restore refuses an environment that is up.
	if _, err := m.Restore(context.Background(), "etl", "before-test"); err == nil || !strings.Contains(err.Error(), "envforge down") {
		t.Errorf("restore while up: %v", err)
	}
	f.Containers = nil // envforge down
	f.VolumeData["etl-warehouse-data"] = []byte("changed since")
	if _, err := m.Restore(context.Background(), "etl", "before-test"); err != nil {
		t.Fatal(err)
	}
	if got := string(f.VolumeData["etl-warehouse-data"]); got != "data/PG_VERSION\x0017" {
		t.Errorf("restored content = %q", got)
	}
	if _, ok := f.Volumes["etl-warehouse-data"]; !ok {
		t.Error("the volume must exist again, with its labels")
	}

	list, err := List(m.Dir, "")
	if err != nil || len(list) != 1 || list[0].Name != "before-test" {
		t.Errorf("list = %+v, %v", list, err)
	}
	if err := Delete(m.Dir, "etl", "before-test"); err != nil {
		t.Fatal(err)
	}
	if list, _ := List(m.Dir, "etl"); len(list) != 0 {
		t.Error("deleted snapshot still listed")
	}
}

func TestRemoteVolumesUseTheirHost(t *testing.T) {
	local, pi := dockertest.New(), dockertest.New()
	pi.Volumes["edge-readings"] = labels.ForEnv("edge")
	pi.VolumeData["edge-readings"] = []byte("data/readings.csv")
	m := manager(t, local)
	m.Remote = map[string]host.Docker{"pi1": pi}

	snap, err := m.Save(context.Background(), "edge", "s1", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Volumes) != 1 || snap.Volumes[0].Host != "pi1" || !strings.HasPrefix(snap.Volumes[0].File, "pi1__") {
		t.Fatalf("volumes = %+v", snap.Volumes)
	}
	pi.VolumeData["edge-readings"] = nil
	if _, err := m.Restore(context.Background(), "edge", "s1"); err != nil {
		t.Fatal(err)
	}
	if string(pi.VolumeData["edge-readings"]) != "data/readings.csv" || len(local.VolumeData) != 0 {
		t.Errorf("restored on the wrong host: pi1 %q, local %v", pi.VolumeData["edge-readings"], local.VolumeData)
	}
}

func TestDamagedArchiveIsNotRestored(t *testing.T) {
	f := dockertest.New()
	f.Volumes["etl-data"] = labels.ForEnv("etl")
	f.VolumeData["etl-data"] = []byte("data/x")
	m := manager(t, f)
	snap, err := m.Save(context.Background(), "etl", "s", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(m.Dir, "etl", "s", snap.Volumes[0].File)
	if err := os.WriteFile(p, []byte("not a gzip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Restore(context.Background(), "etl", "s"); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("err = %v", err)
	}
	if string(f.VolumeData["etl-data"]) != "data/x" {
		t.Error("a damaged archive must not touch the volume")
	}
}

func TestNothingToSave(t *testing.T) {
	m := manager(t, dockertest.New())
	if _, err := m.Save(context.Background(), "web", "s", "", nil); err == nil || !strings.Contains(err.Error(), "no named volumes") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir, "web", "s")); err == nil {
		t.Error("a failed save must not leave a folder")
	}
	if _, err := m.Save(context.Background(), "web", "Bad Name", "", nil); err == nil {
		t.Error("invalid names must be refused")
	}
}
