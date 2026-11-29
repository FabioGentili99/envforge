package build

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/moby/patternmatcher"
	"github.com/moby/patternmatcher/ignorefile"

	"github.com/FabioGentili99/envforge/internal/host"
)

// SSH builds on a remote host's own Docker daemon (ADR-0040): the image is
// built natively for the host's platform (arm64 on a Pi) and lands directly
// in the daemon that runs it, so no image is transferred. A local build
// context is streamed over ssh as a tar archive on stdin; a git context is
// fetched by the host itself.
type SSH struct {
	Target       host.Target
	IdentityFile string
	// Buildx: whether the host has the buildx plugin (BuildKit). Otherwise the
	// legacy `docker build` is used, e.g. with Debian's docker.io package.
	// nil: detect it before each build.
	Buildx *bool
}

// Build runs the build on the host and streams its output to out.
func (b SSH) Build(ctx context.Context, r Request, out io.Writer) error {
	buildx := b.Buildx != nil && *b.Buildx
	if b.Buildx == nil {
		buildx = HasBuildx(ctx, b.Target, b.IdentityFile)
	}
	if !buildx {
		fmt.Fprintf(out, "note: no buildx on %s, using the legacy docker build\n", b.Target.Address)
	}
	args, err := RemoteArgs(r, buildx)
	if err != nil {
		return err
	}
	sshArgs := host.ExecArgs(b.Target, b.IdentityFile, false, append([]string{"docker"}, args...))
	cmd := exec.CommandContext(ctx, "ssh", sshArgs...)
	cmd.Stdout, cmd.Stderr = out, out

	var tarErr chan error
	if r.ContextDir != "" {
		pr, pw := io.Pipe()
		cmd.Stdin = pr
		tarErr = make(chan error, 1)
		go func() {
			err := WriteContext(pw, r.ContextDir)
			pw.CloseWithError(err)
			tarErr <- err
		}()
	}
	runErr := cmd.Run()
	if tarErr != nil {
		if err := <-tarErr; err != nil && runErr == nil {
			runErr = err
		}
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return fmt.Errorf("build on %s exited with code %d", b.Target.Address, exitErr.ExitCode())
		}
		return fmt.Errorf("build on %s: %w", b.Target.Address, runErr)
	}
	return nil
}

// RemoteArgs returns the docker arguments for a build on a remote host. A local
// context is read from stdin ("-"), so the Dockerfile path is relative to it.
func RemoteArgs(r Request, buildx bool) ([]string, error) {
	if (r.GitURL == "") == (r.ContextDir == "") {
		return nil, errors.New("build: exactly one of GitURL or ContextDir must be set")
	}
	args := []string{"build", "--tag", r.Tag}
	if buildx {
		// The default builder's docker driver loads the image into the host's daemon;
		// --load also covers hosts whose default builder is a docker-container one.
		args = []string{"buildx", "build", "--load", "--progress=plain", "--tag", r.Tag}
	}
	for _, k := range slices.Sorted(maps.Keys(r.Labels)) {
		args = append(args, "--label", k+"="+r.Labels[k])
	}
	for _, k := range slices.Sorted(maps.Keys(r.Args)) {
		args = append(args, "--build-arg", k+"="+r.Args[k])
	}
	if r.Dockerfile != "" {
		args = append(args, "--file", filepath.ToSlash(r.Dockerfile))
	}
	if r.GitURL != "" {
		return append(args, GitContext(r.GitURL, r.Ref, r.Dir)), nil
	}
	return append(args, "-"), nil
}

// WriteContext writes dir as a tar archive (the build context), leaving out
// what .dockerignore excludes, exactly as `docker build` would.
func WriteContext(w io.Writer, dir string) error {
	var patterns []string
	if f, err := os.Open(filepath.Join(dir, ".dockerignore")); err == nil {
		patterns, err = ignorefile.ReadAll(f)
		f.Close()
		if err != nil {
			return fmt.Errorf(".dockerignore: %w", err)
		}
	}
	pm, err := patternmatcher.New(patterns)
	if err != nil {
		return fmt.Errorf(".dockerignore: %w", err)
	}

	tw := tar.NewWriter(w)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		// The Dockerfile and .dockerignore are always sent, as with docker build.
		if rel != "Dockerfile" && rel != ".dockerignore" {
			if excluded, err := pm.MatchesOrParentMatches(rel); err != nil {
				return err
			} else if excluded {
				if d.IsDir() && !pm.Exclusions() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = rel
		if d.IsDir() {
			hdr.Name += "/"
		}
		// Windows has no Unix permissions: make files readable and scripts runnable.
		if hdr.Typeflag == tar.TypeReg {
			hdr.Mode = 0o644
			if info.Mode()&0o111 != 0 || strings.HasSuffix(rel, ".sh") {
				hdr.Mode = 0o755
			}
		} else if hdr.Typeflag == tar.TypeDir {
			hdr.Mode = 0o755
		}
		hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

// HasBuildx reports whether the host's docker CLI has the buildx plugin.
func HasBuildx(ctx context.Context, t host.Target, identityFile string) bool {
	args := host.ExecArgs(t, identityFile, false, []string{"docker", "buildx", "version"})
	return exec.CommandContext(ctx, "ssh", args...).Run() == nil
}
