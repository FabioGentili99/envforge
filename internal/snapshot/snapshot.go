// Package snapshot saves and restores the named volumes of an environment
// (ADR-0043), on the local host and on remote hosts alike.
//
// A volume's content is read and written through a helper container that is
// created but never started, with the Docker API's archive endpoints (the ones
// behind `docker cp`): no tools are needed in any image, and it works the same
// over the ssh connection to a remote host.
package snapshot

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
)

// HelperImage carries the helper containers; it is never started.
const HelperImage = "alpine:3.20"

const manifestFile = "manifest.json"

// Snapshot is a saved state of an environment's volumes.
type Snapshot struct {
	Env      string    `json:"env"`
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	SpecPath string    `json:"specPath,omitempty"`
	SpecHash string    `json:"specHash,omitempty"` // sha256 of the spec when saved
	Paused   []string  `json:"paused,omitempty"`   // nodes paused during the copy (crash-consistent)
	Volumes  []Volume  `json:"volumes"`

	dir string
}

// Volume is one saved volume.
type Volume struct {
	Host   string `json:"host"`
	Name   string `json:"name"`
	File   string `json:"file"`
	Bytes  int64  `json:"bytes"`  // compressed size
	SHA256 string `json:"sha256"` // of the compressed file
}

// Size returns the total compressed size.
func (s Snapshot) Size() int64 {
	var n int64
	for _, v := range s.Volumes {
		n += v.Bytes
	}
	return n
}

// Manager saves and restores snapshots.
type Manager struct {
	Docker host.Docker            // the local daemon
	Remote map[string]host.Docker // remote hosts the environment uses
	Dir    string                 // <ENVFORGE_HOME>/snapshots
	Out    io.Writer
	Now    func() time.Time
}

var namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,62})$`)

func (m *Manager) path(env, name string) string { return filepath.Join(m.Dir, env, name) }

func (m *Manager) client(h string) (host.Docker, error) {
	if h == "" || h == "local" {
		return m.Docker, nil
	}
	if d, ok := m.Remote[h]; ok {
		return d, nil
	}
	return nil, fmt.Errorf("not connected to host %s", h)
}

func (m *Manager) clients() map[string]host.Docker {
	out := map[string]host.Docker{"local": m.Docker}
	for name, d := range m.Remote {
		out[name] = d
	}
	return out
}

// Save copies every named volume of the environment into a new snapshot.
// Running nodes are paused during the copy, so the files don't change under it.
func (m *Manager) Save(ctx context.Context, env, name, specPath string, specContent []byte) (*Snapshot, error) {
	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("snapshot name %q: use lowercase letters, digits, '.', '_' and '-'", name)
	}
	dir := m.path(env, name)
	if _, err := os.Stat(dir); err == nil {
		return nil, fmt.Errorf("snapshot %s of %s already exists (envforge snapshot delete %s)", name, env, name)
	}

	snap := &Snapshot{Env: env, Name: name, Created: m.now().UTC(), SpecPath: specPath, dir: dir}
	if len(specContent) > 0 {
		sum := sha256.Sum256(specContent)
		snap.SpecHash = hex.EncodeToString(sum[:])
	}

	// Which volumes, where; which nodes run.
	type hostVolume struct{ host, name string }
	var vols []hostVolume
	var running []struct {
		d    host.Docker
		id   string
		node string
	}
	for h, d := range m.clients() {
		res, err := d.VolumeList(ctx, client.VolumeListOptions{Filters: labels.EnvFilter(env)})
		if err != nil {
			return nil, fmt.Errorf("list volumes on %s: %w", h, err)
		}
		for _, v := range res.Items {
			vols = append(vols, hostVolume{h, v.Name})
		}
		ctrs, err := d.ContainerList(ctx, client.ContainerListOptions{Filters: labels.EnvFilter(env)})
		if err != nil {
			return nil, fmt.Errorf("list containers on %s: %w", h, err)
		}
		for _, c := range ctrs.Items {
			if labels.IsNode(c.Labels) && c.State == container.StateRunning {
				running = append(running, struct {
					d    host.Docker
					id   string
					node string
				}{d, c.ID, c.Labels[labels.Node]})
			}
		}
	}
	if len(vols) == 0 {
		return nil, fmt.Errorf("environment %q has no named volumes to save", env)
	}
	sort.Slice(vols, func(i, j int) bool { return vols[i].host+vols[i].name < vols[j].host+vols[j].name })

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir) // never leave half a snapshot behind
		}
	}()

	// Crash-consistent: freeze the processes so files don't change during the copy.
	for _, r := range running {
		if _, err := r.d.ContainerPause(ctx, r.id, client.ContainerPauseOptions{}); err == nil {
			snap.Paused = append(snap.Paused, r.node)
		}
	}
	defer func() {
		for _, r := range running {
			_, _ = r.d.ContainerUnpause(context.WithoutCancel(ctx), r.id, client.ContainerUnpauseOptions{})
		}
	}()
	if len(snap.Paused) > 0 {
		m.logf("… paused %s during the copy\n", strings.Join(snap.Paused, ", "))
	}

	for _, v := range vols {
		d, _ := m.client(v.host)
		start := time.Now()
		vol, err := m.saveVolume(ctx, d, env, v.host, v.name, dir)
		if err != nil {
			return nil, err
		}
		snap.Volumes = append(snap.Volumes, vol)
		m.logf("✓ saved %s (%s, %s)\n", label(v.host, v.name), human(vol.Bytes), time.Since(start).Round(100*time.Millisecond))
	}
	if len(specContent) > 0 {
		if err := os.WriteFile(filepath.Join(dir, "envforge.yaml"), specContent, 0o644); err != nil {
			return nil, err
		}
	}
	data, _ := json.MarshalIndent(snap, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, manifestFile), append(data, '\n'), 0o644); err != nil {
		return nil, err
	}
	ok = true
	return snap, nil
}

func (m *Manager) saveVolume(ctx context.Context, d host.Docker, env, hostName, volume, dir string) (Volume, error) {
	id, cleanup, err := m.helper(ctx, d, env, volume, true)
	if err != nil {
		return Volume{}, err
	}
	defer cleanup()
	res, err := d.CopyFromContainer(ctx, id, client.CopyFromContainerOptions{SourcePath: "/data"})
	if err != nil {
		return Volume{}, fmt.Errorf("read volume %s: %w", label(hostName, volume), err)
	}
	defer res.Content.Close()

	file := hostName + "__" + volume + ".tar.gz"
	f, err := os.Create(filepath.Join(dir, file))
	if err != nil {
		return Volume{}, err
	}
	h := sha256.New()
	// BestSpeed: volumes are often mostly zeros (e.g. Kafka preallocates sparse index
	// files, which the archive API reads in full); the default level spends seconds on them.
	gz, _ := gzip.NewWriterLevel(io.MultiWriter(f, h), gzip.BestSpeed)
	_, copyErr := io.Copy(gz, res.Content)
	closeErr := errors.Join(gz.Close(), f.Close())
	if err := errors.Join(copyErr, closeErr); err != nil {
		return Volume{}, fmt.Errorf("save volume %s: %w", label(hostName, volume), err)
	}
	info, err := os.Stat(filepath.Join(dir, file))
	if err != nil {
		return Volume{}, err
	}
	return Volume{Host: hostName, Name: volume, File: file, Bytes: info.Size(), SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// Restore replaces the environment's volumes with the snapshot's. The
// environment must be down: a running node would keep using the old data.
func (m *Manager) Restore(ctx context.Context, env, name string) (*Snapshot, error) {
	snap, err := Load(m.Dir, env, name)
	if err != nil {
		return nil, err
	}
	for h, d := range m.clients() {
		ctrs, err := d.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: labels.EnvFilter(env)})
		if err != nil {
			return nil, fmt.Errorf("list containers on %s: %w", h, err)
		}
		for _, c := range ctrs.Items {
			if labels.IsNode(c.Labels) {
				return nil, fmt.Errorf("environment %q is up: run `envforge down` first (volumes are kept), then restore", env)
			}
		}
	}
	for _, v := range snap.Volumes {
		d, err := m.client(v.Host)
		if err != nil {
			return nil, err
		}
		start := time.Now()
		if err := m.restoreVolume(ctx, d, env, snap.dir, v); err != nil {
			return nil, err
		}
		m.logf("✓ restored %s (%s)\n", label(v.Host, v.Name), time.Since(start).Round(100*time.Millisecond))
	}
	return snap, nil
}

func (m *Manager) restoreVolume(ctx context.Context, d host.Docker, env, dir string, v Volume) error {
	f, err := os.Open(filepath.Join(dir, v.File))
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != v.SHA256 {
		return fmt.Errorf("%s is damaged (checksum mismatch): not restoring it", v.File)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s: %w", v.File, err)
	}
	defer gz.Close()

	// Start from an empty volume, so files deleted since the snapshot don't survive.
	if _, err := d.VolumeRemove(ctx, v.Name, client.VolumeRemoveOptions{Force: true}); err != nil && !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("remove volume %s: %w", label(v.Host, v.Name), err)
	}
	if _, err := d.VolumeCreate(ctx, client.VolumeCreateOptions{Name: v.Name, Labels: labels.ForEnv(env)}); err != nil {
		return fmt.Errorf("create volume %s: %w", label(v.Host, v.Name), err)
	}
	id, cleanup, err := m.helper(ctx, d, env, v.Name, false)
	if err != nil {
		return err
	}
	defer cleanup()
	// The archive holds data/..., extracted at / into the volume mounted on /data;
	// CopyUIDGID keeps the owners (Postgres insists on owning its data files).
	_, err = d.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: "/", Content: gz, CopyUIDGID: true})
	if err != nil {
		return fmt.Errorf("write volume %s: %w", label(v.Host, v.Name), err)
	}
	return nil
}

// helper creates (without starting) a container with the volume on /data.
func (m *Manager) helper(ctx context.Context, d host.Docker, env, volume string, readOnly bool) (string, func(), error) {
	if err := (&executor.Executor{Docker: d, Out: m.Out}).EnsureImage(ctx, HelperImage); err != nil {
		return "", nil, err
	}
	l := labels.ForEnv(env)
	l["envforge.snapshot"] = "helper"
	res, err := d.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       "envforge-snapshot-" + volume,
		Config:     &container.Config{Image: HelperImage, Cmd: []string{"true"}, Labels: l},
		HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: volume, Target: "/data", ReadOnly: readOnly}}},
	})
	if err != nil {
		return "", nil, fmt.Errorf("create snapshot helper for %s: %w", volume, err)
	}
	cleanup := func() {
		_, _ = d.ContainerRemove(context.WithoutCancel(ctx), res.ID, client.ContainerRemoveOptions{Force: true})
	}
	return res.ID, cleanup, nil
}

// Load reads a snapshot's manifest.
func Load(dir, env, name string) (*Snapshot, error) {
	p := filepath.Join(dir, env, name)
	data, err := os.ReadFile(filepath.Join(p, manifestFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no snapshot %s of environment %s (envforge snapshot list)", name, env)
	}
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	s.dir = p
	return &s, nil
}

// List returns the snapshots of an environment ("" for all), newest first.
func List(dir, env string) ([]Snapshot, error) {
	pattern := filepath.Join(dir, "*", "*", manifestFile)
	if env != "" {
		pattern = filepath.Join(dir, env, "*", manifestFile)
	}
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var out []Snapshot
	for _, f := range files {
		name := filepath.Base(filepath.Dir(f))
		envName := filepath.Base(filepath.Dir(filepath.Dir(f)))
		s, err := Load(dir, envName, name)
		if err != nil {
			continue
		}
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// Delete removes a snapshot.
func Delete(dir, env, name string) error {
	if _, err := Load(dir, env, name); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(dir, env, name))
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) logf(format string, args ...any) {
	if m.Out != nil {
		fmt.Fprintf(m.Out, format, args...)
	}
}

func label(h, volume string) string {
	if h == "local" || h == "" {
		return volume
	}
	return h + ":" + volume
}

func human(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(b)/(1<<10))
	}
	return fmt.Sprintf("%d B", b)
}

// Human formats a size for the CLI.
func Human(b int64) string { return human(b) }
