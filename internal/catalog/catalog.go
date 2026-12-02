package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	envforge "github.com/FabioGentili99/envforge"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// Template is a catalog entry, loaded from catalog/<name>/template.yaml.
type Template struct {
	Name           string           `yaml:"name"`
	Description    string           `yaml:"description"`
	DefaultVersion string           `yaml:"defaultVersion"`
	MinMemory      string           `yaml:"minMemory"`
	Docs           string           `yaml:"docs"`
	Params         map[string]Param `yaml:"params"`
	// Node is the fragment merged under the user's node. Its strings may use
	// ${version}, ${node} and ${<param>}.
	Node spec.Node `yaml:"node"`
	// Exporter, if set, is a Prometheus exporter added next to the service as
	// node "<node>-exporter" (ADR-0031). It uses the same variables as Node,
	// must declare metrics, and is skipped with params: {exporter: "false"}.
	Exporter *spec.Node `yaml:"exporter"`

	// Source is where the template was loaded from ("built-in" or a path).
	Source string `yaml:"-"`
}

// ExporterParam is added to every template with an exporter.
const ExporterParam = "exporter"

// Param is a template parameter.
type Param struct {
	Default     string `yaml:"default"`
	Description string `yaml:"description"`
	Required    bool   `yaml:"required"`
}

// Catalog is a set of templates indexed by name.
type Catalog struct {
	templates map[string]*Template
}

// Load returns the built-in catalog, overlaid with templates from userDir
// (typically ~/.envforge/catalog), which may add or replace services.
// A missing userDir is not an error.
func Load(userDir string) (*Catalog, error) {
	builtin, err := fs.Sub(envforge.Catalog, "catalog")
	if err != nil {
		return nil, err
	}
	c := &Catalog{templates: map[string]*Template{}}
	if err := c.addFrom(builtin, "built-in"); err != nil {
		return nil, err
	}
	if userDir != "" {
		if _, err := os.Stat(userDir); err == nil {
			if err := c.addFrom(os.DirFS(userDir), userDir); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

// DefaultUserDir returns <ENVFORGE_HOME>/catalog (default ~/.envforge/catalog),
// or "" if the home directory is unknown. Like the rest of envforge's files, it
// follows ENVFORGE_HOME.
func DefaultUserDir() string {
	if h := os.Getenv("ENVFORGE_HOME"); h != "" {
		return filepath.Join(h, "catalog")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".envforge", "catalog")
}

// addFrom loads every <name>/template.yaml found in fsys.
func (c *Catalog) addFrom(fsys fs.FS, source string) error {
	files, err := fs.Glob(fsys, "*/template.yaml")
	if err != nil {
		return err
	}
	for _, f := range files {
		t, err := parseTemplate(fsys, f)
		if err != nil {
			return fmt.Errorf("catalog %s: %s: %w", source, f, err)
		}
		t.Source = source
		if source != "built-in" {
			t.Source = filepath.Join(source, filepath.FromSlash(f))
		}
		c.templates[t.Name] = t
	}
	return nil
}

func parseTemplate(fsys fs.FS, file string) (*Template, error) {
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return nil, err
	}
	var t Template
	if err := yaml.UnmarshalWithOptions(data, &t, yaml.Strict()); err != nil {
		return nil, errors.New(yaml.FormatError(err, false, true))
	}
	if dir := path.Dir(file); t.Name != dir {
		return nil, fmt.Errorf("name %q must match its folder %q", t.Name, dir)
	}
	switch {
	case t.Node.Image == "":
		return nil, errors.New("node.image is required")
	case t.Node.Service != "" || t.Node.Name != "" || len(t.Node.DependsOn) > 0 || len(t.Node.Ports) > 0:
		return nil, errors.New("node must not set name, service, dependsOn or ports (they belong to the user's spec)")
	}
	for _, v := range t.Node.Volumes {
		if m, err := spec.ParseVolume(v, ""); err == nil && m.Type == spec.MountBind {
			return nil, fmt.Errorf("volume %q: templates may only use named volumes", v)
		}
	}
	if _, err := spec.ParseMemory(t.MinMemory); err != nil {
		return nil, fmt.Errorf("minMemory: %w", err)
	}
	if e := t.Exporter; e != nil {
		switch {
		case e.Image == "" || e.Metrics == nil:
			return nil, errors.New("exporter needs an image and metrics")
		case e.Service != "" || e.Name != "" || len(e.DependsOn) > 0 || len(e.Ports) > 0 || len(e.Volumes) > 0:
			return nil, errors.New("exporter must not set name, service, dependsOn, ports or volumes")
		}
		if _, ok := t.Params[ExporterParam]; ok {
			return nil, fmt.Errorf("param %q is reserved for templates with an exporter", ExporterParam)
		}
		if t.Params == nil {
			t.Params = map[string]Param{}
		}
		t.Params[ExporterParam] = Param{Default: "true", Description: `Add a Prometheus exporter as node "<node>-exporter"; "false" skips it.`}
	}
	return &t, nil
}

// Get returns a template by name.
func (c *Catalog) Get(name string) (*Template, error) {
	if t, ok := c.templates[name]; ok {
		return t, nil
	}
	return nil, fmt.Errorf("unknown service %q (available: %s)", name, strings.Join(c.Names(), ", "))
}

// Names returns the sorted template names.
func (c *Catalog) Names() []string {
	names := make([]string, 0, len(c.templates))
	for n := range c.templates {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// ParamNames returns the template's parameter names, sorted.
func (t *Template) ParamNames() []string {
	names := make([]string, 0, len(t.Params))
	for n := range t.Params {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
