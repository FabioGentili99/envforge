package executor

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/labels"
	"github.com/FabioGentili99/envforge/internal/spec"
)

const (
	buildConcurrency  = 2
	buildLogTailLines = 30
)

// prepareImages makes every image of the spec available: images are pulled
// and builds run, all in parallel, before any resource is created.
func (e *Executor) prepareImages(ctx context.Context, s *spec.Spec) error {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return e.pullImages(gctx, s) })
	g.Go(func() error { return e.buildImages(gctx, s) })
	return g.Wait()
}

// pullImages pulls missing images of non-build nodes (bounded by pullConcurrency).
func (e *Executor) pullImages(ctx context.Context, s *spec.Spec) error {
	var images []string
	for _, n := range s.Nodes {
		if n.Build == nil && !slices.Contains(images, n.Image) {
			images = append(images, n.Image)
		}
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(pullConcurrency)
	for _, img := range images {
		g.Go(func() error { return e.EnsureImage(gctx, img) })
	}
	return g.Wait()
}

// EnsureImage pulls the image unless it is already present locally.
func (e *Executor) EnsureImage(ctx context.Context, ref string) error {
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

// buildImages builds the images of build nodes (bounded by buildConcurrency).
// Every `up` rebuilds: BuildKit's cache makes unchanged builds fast, and the
// image always matches the current code. Output is captured and its tail is
// shown only if the build fails; `envforge build` streams it in full.
func (e *Executor) buildImages(ctx context.Context, s *spec.Spec) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(buildConcurrency)
	for _, n := range s.Nodes {
		if n.Build == nil {
			continue
		}
		g.Go(func() error {
			e.logf("… building %s from %s\n", n.Name, BuildSource(s, n))
			start := time.Now()
			var out bytes.Buffer
			if err := e.builder().Build(gctx, BuildRequest(s, n), &out); err != nil {
				if gctx.Err() != nil {
					return gctx.Err()
				}
				return fmt.Errorf("build node %s: %w\n--- last lines of the build output ---\n%s", n.Name, err, tail(out.String(), buildLogTailLines))
			}
			e.logf("✓ built %s (%s)\n", n.Name, time.Since(start).Round(100*time.Millisecond))
			return nil
		})
	}
	return g.Wait()
}

// BuildRequest translates a build node into a build request.
func BuildRequest(s *spec.Spec, n spec.Node) build.Request {
	b := n.Build
	r := build.Request{
		Tag:        spec.BuiltImage(s.Name, n.Name),
		Labels:     labels.ForNode(s.Name, n.Name),
		Dockerfile: b.Dockerfile,
		Args:       b.Args,
	}
	if b.Git != "" {
		r.GitURL, r.Ref, r.Dir = b.Git, b.Ref, b.Dir
	} else {
		r.ContextDir = s.ContextDir(b)
	}
	return r
}

// BuildSource describes where a build node's code comes from, for messages.
func BuildSource(s *spec.Spec, n spec.Node) string {
	b := n.Build
	if b.Git == "" {
		return s.ContextDir(b)
	}
	return build.GitContext(b.Git, b.Ref, b.Dir)
}

func (e *Executor) builder() build.Builder {
	if e.Builder != nil {
		return e.Builder
	}
	return build.DockerCLI{}
}

// tail returns the last n lines of s.
func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
