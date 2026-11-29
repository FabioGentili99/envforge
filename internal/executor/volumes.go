package executor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// VolumeName returns the Docker volume name of a named volume, e.g. "deps-pgdata".
func VolumeName(env, name string) string { return env + "-" + name }

// hostVolume is a named volume on a host. Volumes live on the host of the
// node that mounts them: a Pi's data stays on the Pi.
type hostVolume struct {
	host, name string
}

func (v hostVolume) String() string {
	if v.host == spec.LocalHost {
		return v.name
	}
	return v.host + ":" + v.name
}

func volumeNames(vols []hostVolume) []string {
	out := make([]string, len(vols))
	for i, v := range vols {
		out[i] = v.String()
	}
	return out
}

// ensureVolumes creates the named volumes of the spec that don't exist yet and
// returns the ones it created, so a failed `up` can remove exactly those.
// Existing volumes are reused: their data survives `down` (ADR-0023).
func (e *Executor) ensureVolumes(ctx context.Context, s *spec.Spec) (created []hostVolume, err error) {
	existing, err := e.volumes(ctx, s.Name)
	if err != nil {
		return nil, err
	}
	for _, n := range s.Nodes {
		mounts, err := s.Mounts(n)
		if err != nil {
			return created, err
		}
		d, err := e.client(n.HostName())
		if err != nil {
			return created, err
		}
		for _, m := range mounts {
			v := hostVolume{n.HostName(), VolumeName(s.Name, m.Source)}
			if m.Type != spec.MountVolume || slices.Contains(existing, v) || slices.Contains(created, v) {
				continue
			}
			if _, err := d.VolumeCreate(ctx, client.VolumeCreateOptions{Name: v.name, Labels: labels.ForEnv(s.Name)}); err != nil {
				return created, fmt.Errorf("create volume %s: %w", v, err)
			}
			created = append(created, v)
			e.logf("✓ volume %s\n", v)
		}
	}
	return created, nil
}

// volumes lists an environment's volumes on every host.
func (e *Executor) volumes(ctx context.Context, env string) ([]hostVolume, error) {
	var out []hostVolume
	for _, hc := range e.clients() {
		res, err := hc.d.VolumeList(ctx, client.VolumeListOptions{Filters: labels.EnvFilter(env)})
		if err != nil {
			return nil, fmt.Errorf("list volumes on %s: %w", hc.name, err)
		}
		for _, v := range res.Items {
			out = append(out, hostVolume{hc.name, v.Name})
		}
	}
	slices.SortFunc(out, func(a, b hostVolume) int { return strings.Compare(a.String(), b.String()) })
	return out, nil
}

// removeVolumes deletes the given volumes, ignoring ones that are already gone.
func (e *Executor) removeVolumes(ctx context.Context, vols []hostVolume) error {
	var errs []error
	for _, v := range vols {
		d, err := e.client(v.host)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if _, err := d.VolumeRemove(ctx, v.name, client.VolumeRemoveOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("remove volume %s: %w", v, err))
			continue
		}
		e.logf("✓ removed volume %s\n", v)
	}
	return errors.Join(errs...)
}

// mounts translates a node's volumes into Docker mounts.
func mounts(env string, vms []spec.VolumeMount) []mount.Mount {
	out := make([]mount.Mount, 0, len(vms))
	for _, m := range vms {
		mt := mount.Mount{Type: mount.TypeBind, Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly}
		if m.Type == spec.MountVolume {
			mt.Type, mt.Source = mount.TypeVolume, VolumeName(env, m.Source)
		}
		out = append(out, mt)
	}
	return out
}
