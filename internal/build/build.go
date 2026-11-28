package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Request describes one image build.
type Request struct {
	Tag    string            // e.g. envforge/etl-processor:latest
	Labels map[string]string // added to the image
	// Exactly one of GitURL or ContextDir is set.
	GitURL     string // public repository URL
	Ref        string // branch, tag or commit (git only)
	Dir        string // context subdirectory (git only; already part of ContextDir for local builds)
	ContextDir string // absolute local build context
	Dockerfile string // relative to the context; "" means Dockerfile
	Args       map[string]string
}

// Builder builds images. The executor depends on this interface so tests can fake it.
type Builder interface {
	Build(ctx context.Context, r Request, out io.Writer) error
}

// DockerCLI builds with `docker buildx build` (ADR-0025). BuildKit fetches git
// contexts itself, caches layers, and can later target several architectures.
type DockerCLI struct{}

// Build runs the build and streams its plain-text progress to out.
func (DockerCLI) Build(ctx context.Context, r Request, out io.Writer) error {
	args, err := Args(r)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("docker buildx build exited with code %d", exitErr.ExitCode())
		}
		return fmt.Errorf("run docker buildx (is the docker CLI installed?): %w", err)
	}
	return nil
}

// Args returns the `docker` arguments for a build request.
func Args(r Request) ([]string, error) {
	if (r.GitURL == "") == (r.ContextDir == "") {
		return nil, errors.New("build: exactly one of GitURL or ContextDir must be set")
	}
	args := []string{"buildx", "build", "--load", "--progress=plain", "--tag", r.Tag}
	for _, k := range slices.Sorted(maps.Keys(r.Labels)) {
		args = append(args, "--label", k+"="+r.Labels[k])
	}
	for _, k := range slices.Sorted(maps.Keys(r.Args)) {
		args = append(args, "--build-arg", k+"="+r.Args[k])
	}

	if r.GitURL != "" {
		// For git contexts the Dockerfile path is resolved inside the context.
		if r.Dockerfile != "" {
			args = append(args, "--file", r.Dockerfile)
		}
		return append(args, GitContext(r.GitURL, r.Ref, r.Dir)), nil
	}
	if r.Dockerfile != "" {
		args = append(args, "--file", filepath.Join(r.ContextDir, filepath.FromSlash(r.Dockerfile)))
	}
	return append(args, r.ContextDir), nil
}

// GitContext formats a BuildKit git context: URL[.git][#ref][:dir].
// The ".git" suffix makes BuildKit treat an https URL as a repository rather
// than a tarball.
func GitContext(url, ref, dir string) string {
	url = strings.TrimSuffix(url, "/")
	if !strings.HasSuffix(url, ".git") {
		url += ".git"
	}
	dir = strings.Trim(strings.ReplaceAll(dir, `\`, "/"), "/")
	switch {
	case ref == "" && dir == "":
		return url
	case dir == "":
		return url + "#" + ref
	default:
		return url + "#" + ref + ":" + dir
	}
}
