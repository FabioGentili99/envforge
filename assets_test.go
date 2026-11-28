package envforge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/FabioGentili99/envforge/internal/spec"
)

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	data, err := Schema.ReadFile("schema/envforge.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("envforge.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("envforge.schema.json")
	if err != nil {
		t.Fatalf("schema does not compile: %v", err)
	}
	return s
}

func validateYAML(t *testing.T, s *jsonschema.Schema, y []byte) error {
	t.Helper()
	js, err := yaml.YAMLToJSON(y)
	if err != nil {
		t.Fatalf("YAML to JSON: %v", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(inst)
}

// Every example must be valid according to the schema editors use.
func TestExamplesMatchSchema(t *testing.T) {
	s := compileSchema(t)
	files, err := filepath.Glob(filepath.Join("examples", "*", "envforge.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples found: %v", err)
	}
	files = append(files, filepath.Join("platform", "envforge.yaml")) // the platform is a spec too
	for _, f := range files {
		t.Run(filepath.Base(filepath.Dir(f)), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := validateYAML(t, s, data); err != nil {
				t.Errorf("%s does not match the schema:\n%v", f, err)
			}
		})
	}
}

func TestSchemaRejectsInvalidSpecs(t *testing.T) {
	s := compileSchema(t)
	head := "apiVersion: envforge/v1\nname: x\nnodes:\n"
	tests := map[string]string{
		"unknown field":         head + "  - {name: a, image: i, imge: j}",
		"no source":             head + "  - {name: a}",
		"two sources":           head + "  - {name: a, image: i, service: postgres}",
		"params without svc":    head + "  - {name: a, image: i, params: {x: y}}",
		"bad port":              head + "  - {name: a, image: i, ports: [\"80:http\"]}",
		"bad memory":            head + "  - {name: a, image: i, resources: {memory: lots}}",
		"bad duration":          head + "  - {name: a, image: i, healthcheck: {cmd: x, interval: soon}}",
		"healthcheck no cmd":    head + "  - {name: a, image: i, healthcheck: {interval: 1s}}",
		"build git and path":    head + "  - {name: a, build: {git: \"https://x/y\", path: ./y}}",
		"build ssh url":         head + "  - {name: a, build: {git: \"git@github.com:u/r\"}}",
		"build ref without git": head + "  - {name: a, build: {path: ./y, ref: main}}",
		"uppercase name":        head + "  - {name: Web, image: i}",
		"wrong apiVersion":      "apiVersion: v2\nname: x\nnodes: [{name: a, image: i}]",
	}
	for name, y := range tests {
		t.Run(name, func(t *testing.T) {
			if err := validateYAML(t, s, []byte(y)); err == nil {
				t.Errorf("schema accepted an invalid spec:\n%s", y)
			}
		})
	}
}

func TestSchemaAcceptsVariablesInPatternedFields(t *testing.T) {
	s := compileSchema(t)
	y := "apiVersion: envforge/v1\nname: x\nnodes:\n" +
		"  - name: a\n    image: i\n    ports: [\"${API_PORT}:80\", 8080]\n" +
		"    resources: {memory: \"${MEM:-256Mi}\"}\n    healthcheck: {cmd: x, interval: \"${HC_INTERVAL}\"}\n"
	if err := validateYAML(t, s, []byte(y)); err != nil {
		t.Errorf("schema must accept ${VAR} values: %v", err)
	}
}

// The schema must describe exactly the fields of the Go spec types, so that
// adding a field in Go without documenting it for editors fails the build.
func TestSchemaMatchesGoTypes(t *testing.T) {
	data, _ := Schema.ReadFile("schema/envforge.schema.json")
	var doc struct {
		Properties map[string]any `json:"properties"`
		Defs       map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	pairs := map[string]struct {
		goType     reflect.Type
		properties map[string]any
	}{
		"(root)":      {reflect.TypeFor[spec.Spec](), doc.Properties},
		"node":        {reflect.TypeFor[spec.Node](), doc.Defs["node"].Properties},
		"resources":   {reflect.TypeFor[spec.Resources](), doc.Defs["resources"].Properties},
		"healthcheck": {reflect.TypeFor[spec.Healthcheck](), doc.Defs["healthcheck"].Properties},
		"build":       {reflect.TypeFor[spec.Build](), doc.Defs["build"].Properties},
		"metrics":     {reflect.TypeFor[spec.Metrics](), doc.Defs["metrics"].Properties},
	}
	for name, p := range pairs {
		var goFields, schemaFields []string
		for i := range p.goType.NumField() {
			tag, _, _ := strings.Cut(p.goType.Field(i).Tag.Get("yaml"), ",")
			if tag != "" && tag != "-" {
				goFields = append(goFields, tag)
			}
		}
		for k := range p.properties {
			schemaFields = append(schemaFields, k)
		}
		slices.Sort(goFields)
		slices.Sort(schemaFields)
		if !slices.Equal(goFields, schemaFields) {
			t.Errorf("%s: Go fields %v != schema properties %v", name, goFields, schemaFields)
		}
	}
}
