package executor

import (
	"context"
	"fmt"
	"slices"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/FabioGentili99/envforge/internal/spec"
)

// pullImages makes every image of the spec available locally, pulling missing
// ones in parallel (bounded by pullConcurrency).
func (e *Executor) pullImages(ctx context.Context, s *spec.Spec) error {
	var images []string
	for _, n := range s.Nodes {
		if !slices.Contains(images, n.Image) {
			images = append(images, n.Image)
		}
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(pullConcurrency)
	for _, img := range images {
		g.Go(func() error { return e.ensureImage(gctx, img) })
	}
	return g.Wait()
}

// ensureImage pulls the image unless it is already present locally.
func (e *Executor) ensureImage(ctx context.Context, ref string) error {
	_, err := e.Docker.ImageInspect(ctx, ref)
	if err == nil {
		return nil
	}
	if !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("inspect image %s: %w", ref, err)
	}
	e.logf("… pulling %s\n", ref)
	resp, err := e.Docker.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	defer resp.Close()
	if err := resp.Wait(ctx); err != nil {
		return fmt.Errorf("pull image %s: %w", ref, err)
	}
	e.logf("✓ pulled %s\n", ref)
	return nil
}
