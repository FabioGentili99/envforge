package catalog

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FabioGentili99/envforge/internal/spec"
)

func builtin(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return c
}

// Every built-in template must expand, with default params, into a valid spec.
// This guards contributors adding a new service.
func TestBuiltinTemplatesExpandToValidSpecs(t *testing.T) {
	c := builtin(t)
	if want := []string{"kafka", "nginx", "postgres", "redis"}; !slices.Equal(c.Names(), want) {
		t.Errorf("Names() = %v, want %v", c.Names(), want)
	}
	for _, name := range c.Names() {
		t.Run(name, func(t *testing.T) {
			s := &spec.Spec{APIVersion: spec.APIVersion, Name: "t", Nodes: []spec.Node{{Name: "n1", Service: name}}}
			if err := c.Expand(s); err != nil {
				t.Fatalf("Expand: %v", err)
			}
			if err := s.Validate(); err != nil {
				t.Fatalf("expanded spec is invalid: %v", err)
			}
			n := s.Nodes[0]
			if n.Image == "" || strings.Contains(n.Image, "${") {
				t.Errorf("image = %q, want a resolved reference", n.Image)
			}
			if n.Healthcheck == nil {
				t.Error("catalog services must define a healthcheck")
			}
		})
	}
}

func TestExpandMergesUserFields(t *testing.T) {
	s := &spec.Spec{APIVersion: spec.APIVersion, Name: "shop", Nodes: []spec.Node{{
		Name:      "warehouse",
		Service:   "postgres",
		Version:   "16",
		Params:    map[string]string{"database": "analytics", "password": "s3cret"},
		Env:       map[string]string{"TZ": "UTC", "POSTGRES_USER": "admin"},
		Ports:     []string{"15432:5432"},
		Volumes:   []string{"./init:/docker-entrypoint-initdb.d:ro", "wh:/var/lib/postgresql/data"},
		Resources: spec.Resources{Memory: "1Gi"},
		DependsOn: []string{"other"},
	}}}
	if err := builtin(t).Expand(s); err != nil {
		t.Fatal(err)
	}
	n := s.Nodes[0]

	if n.Image != "postgres:16-alpine" {
		t.Errorf("image = %q, want postgres:16-alpine (version override)", n.Image)
	}
	wantEnv := map[string]string{"POSTGRES_DB": "analytics", "POSTGRES_PASSWORD": "s3cret", "POSTGRES_USER": "admin", "TZ": "UTC"}
	for k, v := range wantEnv {
		if n.Env[k] != v {
			t.Errorf("env %s = %q, want %q (params fill the template, user env wins)", k, n.Env[k], v)
		}
	}
	if !strings.Contains(n.Healthcheck.Cmd, "-d analytics") {
		t.Errorf("healthcheck = %q, want params substituted", n.Healthcheck.Cmd)
	}
	// The user's volume at the same target replaces the template's "warehouse-data".
	if want := []string{"./init:/docker-entrypoint-initdb.d:ro", "wh:/var/lib/postgresql/data"}; !slices.Equal(n.Volumes, want) {
		t.Errorf("volumes = %v, want %v", n.Volumes, want)
	}
	if n.Resources.Memory != "1Gi" || n.Resources.CPUs != 1 {
		t.Errorf("resources = %+v, want memory from user, cpus from template", n.Resources)
	}
	if !slices.Equal(n.Ports, []string{"15432:5432"}) || !slices.Equal(n.DependsOn, []string{"other"}) {
		t.Errorf("ports/dependsOn must come from the user: %v %v", n.Ports, n.DependsOn)
	}

	// The template itself must not have been modified by the expansion.
	tmpl, _ := builtin(t).Get("postgres")
	if tmpl.Node.Env["POSTGRES_DB"] != "${database}" {
		t.Errorf("template mutated: %v", tmpl.Node.Env)
	}
}

func TestExpandVolumeNamesArePerNode(t *testing.T) {
	s := &spec.Spec{APIVersion: spec.APIVersion, Name: "t", Nodes: []spec.Node{
		{Name: "primary", Service: "postgres"},
		{Name: "replica", Service: "postgres"},
	}}
	if err := builtin(t).Expand(s); err != nil {
		t.Fatal(err)
	}
	primary, replica := nodeByName(t, s, "primary"), nodeByName(t, s, "replica")
	if primary.Volumes[0] == replica.Volumes[0] {
		t.Errorf("two postgres nodes share a volume: %v", primary.Volumes)
	}
}

func nodeByName(t *testing.T, s *spec.Spec, name string) spec.Node {
	t.Helper()
	for _, n := range s.Nodes {
		if n.Name == name {
			return n
		}
	}
	t.Fatalf("no node %s", name)
	return spec.Node{}
}

func TestExpandAddsExporterNode(t *testing.T) {
	s := &spec.Spec{APIVersion: spec.APIVersion, Name: "t", Nodes: []spec.Node{
		{Name: "db", Service: "postgres", Params: map[string]string{"database": "analytics", "user": "etl"}},
		{Name: "app", Image: "app:1", DependsOn: []string{"db"}},
	}}
	if err := builtin(t).Expand(s); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range s.Nodes {
		names = append(names, n.Name)
	}
	if !slices.Equal(names, []string{"db", "db-exporter", "app"}) {
		t.Fatalf("nodes = %v, want the exporter right after its service", names)
	}
	exp := nodeByName(t, s, "db-exporter")
	if !slices.Equal(exp.DependsOn, []string{"db"}) || exp.Metrics == nil || exp.Metrics.Port != 9187 {
		t.Errorf("exporter = %+v", exp)
	}
	if got := exp.Env["DATA_SOURCE_URI"]; got != "db:5432/analytics?sslmode=disable" || exp.Env["DATA_SOURCE_USER"] != "etl" {
		t.Errorf("exporter variables not expanded: %v", exp.Env)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("expanded spec invalid: %v", err)
	}
}

func TestExporterCanBeDisabled(t *testing.T) {
	for value, want := range map[string]int{"false": 1, "true": 2} {
		s := &spec.Spec{APIVersion: spec.APIVersion, Name: "t", Nodes: []spec.Node{
			{Name: "cache", Service: "redis", Params: map[string]string{"exporter": value}},
		}}
		if err := builtin(t).Expand(s); err != nil {
			t.Fatal(err)
		}
		if len(s.Nodes) != want {
			t.Errorf("exporter=%s: %d nodes, want %d", value, len(s.Nodes), want)
		}
	}
	s := &spec.Spec{Name: "t", Nodes: []spec.Node{{Name: "c", Service: "redis", Params: map[string]string{"exporter": "no"}}}}
	if err := builtin(t).Expand(s); err == nil || !strings.Contains(err.Error(), `must be "true" or "false"`) {
		t.Errorf("err = %v", err)
	}
}

func TestExpandErrors(t *testing.T) {
	tests := []struct {
		name    string
		node    spec.Node
		wantErr string
	}{
		{"unknown service", spec.Node{Name: "a", Service: "mongo"}, `unknown service "mongo" (available: kafka, nginx, postgres, redis)`},
		{"unknown param", spec.Node{Name: "a", Service: "postgres", Params: map[string]string{"pasword": "x"}}, `unknown param "pasword"`},
		{"memory below minimum", spec.Node{Name: "a", Service: "kafka", Resources: spec.Resources{Memory: "256Mi"}}, "below the minimum for kafka (768Mi)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &spec.Spec{APIVersion: spec.APIVersion, Name: "t", Nodes: []spec.Node{tt.node}}
			err := builtin(t).Expand(s)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestUserCatalogOverridesBuiltin(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("redis/template.yaml", "name: redis\ndescription: my redis\ndefaultVersion: \"8\"\nnode:\n  image: redis:${version}\n  healthcheck: {cmd: redis-cli ping}\n")
	write("mongo/template.yaml", "name: mongo\ndescription: added\ndefaultVersion: \"8\"\nnode:\n  image: mongo:${version}\n  healthcheck: {cmd: mongosh --eval 1}\n")

	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := c.Get("redis")
	if r.Description != "my redis" || !strings.Contains(r.Source, dir) {
		t.Errorf("redis not overridden: %+v", r)
	}
	if _, err := c.Get("mongo"); err != nil {
		t.Errorf("user template not added: %v", err)
	}
	if _, err := c.Get("postgres"); err != nil {
		t.Errorf("built-in templates must remain: %v", err)
	}

	write("bad/template.yaml", "name: wrong\nnode: {image: x}\n")
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "must match its folder") {
		t.Errorf("error = %v, want name/folder mismatch", err)
	}
}

func TestUserDirFollowsEnvforgeHome(t *testing.T) {
	t.Setenv("ENVFORGE_HOME", filepath.Join("x", "home"))
	if got, want := DefaultUserDir(), filepath.Join("x", "home", "catalog"); got != want {
		t.Errorf("DefaultUserDir() = %q, want %q", got, want)
	}
}
