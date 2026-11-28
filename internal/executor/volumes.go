package executor

import (
	"context"
	"errors"
	"fmt"
	"slices"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// VolumeName returns the Docker volume name of a named volume, e.g. "deps-pgdata".
func VolumeName(env, name string) string { return env + "-" + name }

// ensureVolumes creates the named volumes of the spec that don't exist yet and
// returns the ones it created, so a failed `up` can remove exactly those.
// Existing volumes are reused: their data survives `down` (ADR-0023).
func (e *Executor) ensureVolumes(ctx context.Context, s *spec.Spec) (created []string, err error) {
	existing, err := e.volumes(ctx, s.Name)
	if err != nil {
		return nil, err
	}
	for _, n := range s.Nodes {
		mounts, err := s.Mounts(n)
		if err != nil {
			return created, err
		}
		for _, m := range mounts {
			name := VolumeName(s.Name, m.Source)
			if m.Type != spec.MountVolume || slices.Contains(existing, name) || slices.Contains(created, name) {
				continue
			}
			if _, err := e.Docker.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Labels: labels.ForEnv(s.Name)}); err != nil {
				return created, fmt.Errorf("create volume %s: %w", name, err)
			}
			created = append(created, name)
			e.logf("✓ volume %s\n", name)
		}
	}
	return created, nil
}

// volumes lists the names of an environment's volumes.
func (e *Executor) volumes(ctx context.Context, env string) ([]string, error) {
	res, err := e.Docker.VolumeList(ctx, client.VolumeListOptions{Filters: labels.EnvFilter(env)})
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}
	names := make([]string, 0, len(res.Items))
	for _, v := range res.Items {
		names = append(names, v.Name)
	}
	slices.Sort(names)
	return names, nil
}

// removeVolumes deletes the given volumes, ignoring ones that are already gone.
func (e *Executor) removeVolumes(ctx context.Context, names []string) error {
	var errs []error
	for _, name := range names {
		if _, err := e.Docker.VolumeRemove(ctx, name, client.VolumeRemoveOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("remove volume %s: %w", name, err))
			continue
		}
		e.logf("✓ removed volume %s\n", name)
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
