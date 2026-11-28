package spec

import (
	"fmt"
	"os"

	"github.com/goccy/go-yaml"
)

// Load reads, parses and validates the spec at path.
func Load(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse decodes and validates a spec from YAML bytes.
// Unknown fields are rejected, so typos are caught early.
func Parse(data []byte) (*Spec, error) {
	var s Spec
	if err := yaml.UnmarshalWithOptions(data, &s, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("invalid YAML:\n%s", yaml.FormatError(err, false, true))
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}
