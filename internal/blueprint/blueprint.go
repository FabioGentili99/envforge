// Package blueprint scaffolds starter projects from the embedded examples
// (`envforge init`, ADR-0042).
package blueprint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"

	envforge "github.com/FabioGentili99/envforge"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// SchemaURL is where editors find the schema once envforge is published; inside
// the repository, examples use a relative path instead.
const SchemaURL = "https://raw.githubusercontent.com/FabioGentili99/envforge/main/schema/envforge.schema.json"

// Blueprint is a starter project.
type Blueprint struct {
	Name        string `yaml:"name"`
	Example     string `yaml:"example"` // folder under examples/
	Description string `yaml:"description"`
}

// List returns the built-in blueprints.
func List() ([]Blueprint, error) {
	data, err := envforge.Blueprints.ReadFile("blueprints/blueprints.yaml")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Blueprints []Blueprint `yaml:"blueprints"`
	}
	if err := yaml.UnmarshalWithOptions(data, &doc, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("blueprints.yaml: %w", err)
	}
	return doc.Blueprints, nil
}

// Get returns a blueprint by name.
func Get(name string) (Blueprint, error) {
	all, err := List()
	if err != nil {
		return Blueprint{}, err
	}
	var names []string
	for _, b := range all {
		if b.Name == name {
			return b, nil
		}
		names = append(names, b.Name)
	}
	return Blueprint{}, fmt.Errorf("unknown blueprint %q (blueprints: %s)", name, strings.Join(names, ", "))
}

// Options configures Init.
type Options struct {
	Dir   string // target folder (created)
	Name  string // environment name; "" keeps the blueprint's
	Force bool   // allow a non-empty target folder
}

// Result reports what Init did.
type Result struct {
	Env   string   // the environment name in the new project
	Files []string // files written, relative to Dir
}

var envNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Init copies the blueprint's example into opts.Dir and adapts it to its new
// home: paths in comments, the editor schema, and the environment name.
func Init(b Blueprint, opts Options) (Result, error) {
	var res Result
	if opts.Name != "" && !envNamePattern.MatchString(opts.Name) {
		return res, fmt.Errorf("name %q must be a lowercase DNS label (a-z, 0-9, '-')", opts.Name)
	}
	if entries, err := os.ReadDir(opts.Dir); err == nil && len(entries) > 0 && !opts.Force {
		return res, fmt.Errorf("%s is not empty (use --force to write into it anyway)", opts.Dir)
	}

	root := "examples/" + b.Example
	specData, err := envforge.Examples.ReadFile(root + "/" + spec.DefaultFile)
	if err != nil {
		return res, fmt.Errorf("blueprint %s: %w", b.Name, err)
	}
	var head struct {
		Name  string `yaml:"name"`
		Nodes []struct {
			Name string `yaml:"name"`
		} `yaml:"nodes"`
	}
	if err := yaml.Unmarshal(specData, &head); err != nil {
		return res, fmt.Errorf("blueprint %s: %w", b.Name, err)
	}
	res.Env = head.Name
	var rename func(string) string
	if opts.Name != "" && opts.Name != head.Name {
		res.Env = opts.Name
		rename = renamer(head.Name, opts.Name, head.Nodes)
	}

	err = fs.WalkDir(envforge.Examples, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		base := path.Base(p)
		switch {
		case d.IsDir() && base == "__pycache__":
			return fs.SkipDir
		case d.IsDir() || rel == "":
			return nil
		case base == ".env": // local secrets of whoever built the binary; .env.example is kept
			return nil
		}
		data, err := envforge.Examples.ReadFile(p)
		if err != nil {
			return err
		}
		if isText(base) {
			data = []byte(adapt(string(data), b.Example, rename))
		}
		dst := filepath.Join(opts.Dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(base, ".sh") {
			mode = 0o755
		}
		if err := os.WriteFile(dst, data, mode); err != nil {
			return err
		}
		res.Files = append(res.Files, rel)
		return nil
	})
	if err != nil {
		return res, err
	}
	if len(res.Files) == 0 {
		return res, errors.New("blueprint has no files")
	}
	return res, nil
}

// adapt rewrites what only made sense inside the repository.
func adapt(text, example string, rename func(string) string) string {
	text = strings.ReplaceAll(text, "examples/"+example+"/", "")
	text = strings.ReplaceAll(text, "$schema=../../schema/envforge.schema.json", "$schema="+SchemaURL)
	text = strings.ReplaceAll(text, "../../schema/envforge.schema.json", SchemaURL)
	if rename != nil {
		text = rename(text)
	}
	return text
}

// renamer replaces the environment name where it appears as such: the spec's
// name, --env flags, and container names (<env>-<node>).
func renamer(old, name string, nodes []struct {
	Name string `yaml:"name"`
}) func(string) string {
	nameLine := regexp.MustCompile(`(?m)^name: ` + regexp.QuoteMeta(old) + `\s*$`)
	envFlag := regexp.MustCompile(`--env ` + regexp.QuoteMeta(old) + `\b`)
	var containers []*regexp.Regexp
	var replacements []string
	for _, n := range nodes {
		containers = append(containers, regexp.MustCompile(`\b`+regexp.QuoteMeta(old+"-"+n.Name)+`\b`))
		replacements = append(replacements, name+"-"+n.Name)
	}
	return func(text string) string {
		text = nameLine.ReplaceAllString(text, "name: "+name)
		text = envFlag.ReplaceAllString(text, "--env "+name)
		for i, re := range containers {
			text = re.ReplaceAllString(text, replacements[i])
		}
		return text
	}
}

func isText(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".yaml", ".yml", ".md", ".txt", ".conf", ".py", ".sql", ".html", ".sh", ".example", "":
		return true
	}
	return false
}
