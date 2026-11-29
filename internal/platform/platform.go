// Package platform manages the long-lived monitoring stack shared by all
// environments (ADR-0011, ADR-0028).
//
// The platform is an ordinary envforge environment named "platform". Its spec
// and config files are embedded in the binary (platform/ at the repository
// root) and copied to <ENVFORGE_HOME>/platform before every `platform up`, so
// the executor can bind-mount them like any user file.
package platform

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	envforge "github.com/FabioGentili99/envforge"
	"github.com/FabioGentili99/envforge/internal/spec"
	"github.com/FabioGentili99/envforge/internal/state"
)

// Name is the environment name of the platform. User environments can't use it.
const Name = "platform"

// URLs of the platform services, published on localhost only.
const (
	GrafanaURL      = "http://localhost:3000"
	PrometheusURL   = "http://localhost:9090"
	LokiURL         = "http://localhost:3100"
	AlertmanagerURL = "http://localhost:9093"
)

// Node names of the platform services.
const (
	Grafana    = "grafana"
	Prometheus = "prometheus"
	Alloy      = "alloy"
)

// ScraperContainer is the container that scrapes service metrics and is
// attached to every environment network (ADR-0031).
const ScraperContainer = Name + "-" + Alloy

// Dir returns the folder holding the platform's copied spec and config files.
func Dir() (string, error) {
	home, err := state.Home()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, Name), nil
}

// SpecPath returns the path of the copied platform spec.
func SpecPath(dir string) string { return filepath.Join(dir, spec.DefaultFile) }

// Install copies the embedded platform files to dir, overwriting earlier
// copies and deleting files a previous envforge version installed but this one
// no longer has. The folder holds no runtime state: it is safe to delete.
func Install(dir string) error {
	root, err := fs.Sub(envforge.Platform, "platform")
	if err != nil {
		return err
	}
	if err := prune(root, dir); err != nil {
		return err
	}
	return fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := fs.ReadFile(root, p)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return fmt.Errorf("install platform file %s: %w", p, err)
		}
		return nil
	})
}

// prune deletes installed files that are not embedded (anymore).
func prune(root fs.FS, dir string) error {
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			return nil
		}
		if _, err := fs.Stat(root, rel); errors.Is(err, fs.ErrNotExist) {
			return os.Remove(p)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) { // first install
		return nil
	}
	return err
}

// Load installs the platform files and returns the platform spec.
func Load() (*spec.Spec, string, error) {
	dir, err := Dir()
	if err != nil {
		return nil, "", err
	}
	if err := Install(dir); err != nil {
		return nil, "", err
	}
	s, err := spec.Load(SpecPath(dir))
	if err != nil {
		return nil, "", fmt.Errorf("platform spec: %w", err)
	}
	return s, dir, nil
}

// DashboardURL links to the environment overview dashboard of env.
func DashboardURL(env string) string {
	return GrafanaURL + "/d/envforge-env?var-env=" + env
}
