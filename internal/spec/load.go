package spec

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/goccy/go-yaml"
)

// Load reads the spec at path and prepares it for use:
//
//  1. variables come from the process environment, then from a .env file next to the spec,
//  2. ${VAR} references are substituted,
//  3. the spec is validated, and bind mount sources must exist.
func Load(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return LoadData(path, data)
}

// LoadData is Load with the content given instead of read from path, e.g. an
// unsaved edit (ADR-0045). Variables and relative paths still come from path's directory.
func LoadData(path string, data []byte) (*Spec, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	dotenv, err := ReadDotEnv(filepath.Join(dir, ".env"))
	if err != nil {
		return nil, err
	}
	lookup := func(name string) (string, bool) {
		if v, ok := os.LookupEnv(name); ok { // the shell wins over .env, as in Docker Compose
			return v, true
		}
		v, ok := dotenv[name]
		return v, ok
	}

	s, err := ParseWith(data, dir, lookup)
	if err != nil {
		return nil, err
	}
	if err := s.checkLocalPaths(); err != nil {
		return nil, err
	}
	return s, nil
}

// Parse decodes and validates a spec, taking variables from the process
// environment and resolving relative paths against the current directory.
func Parse(data []byte) (*Spec, error) {
	return ParseWith(data, ".", os.LookupEnv)
}

// ParseWith decodes a spec, substitutes variables using lookup, and validates it.
// Unknown fields are rejected, so typos are caught early.
func ParseWith(data []byte, dir string, lookup LookupFunc) (*Spec, error) {
	var s Spec
	if err := yaml.UnmarshalWithOptions(data, &s, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("invalid YAML:\n%s", yaml.FormatError(err, false, true))
	}
	s.Dir = dir
	if err := s.Interpolate(lookup); err != nil {
		return nil, err
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}
