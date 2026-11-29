package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FabioGentili99/envforge/internal/spec"
)

func TestInstallWritesFilesAndPrunesStaleOnes(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "grafana", "dashboards", "removed-in-this-version.json")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"envforge.yaml", "prometheus/prometheus.yml", "grafana/dashboards/environment.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(want))); err != nil {
			t.Errorf("%s not installed: %v", want, err)
		}
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("stale file from an older version was not removed")
	}
	// Installing twice is fine (every `platform up` does it).
	if err := Install(dir); err != nil {
		t.Fatalf("second install: %v", err)
	}
}

func TestEmbeddedSpecIsValid(t *testing.T) {
	dir := t.TempDir()
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(SpecPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	// ParseWith validates without checking that /sys etc. exist on the test machine.
	s, err := spec.ParseWith(data, dir, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatalf("platform spec: %v", err)
	}
	if s.Name != Name {
		t.Errorf("name = %q, want %q", s.Name, Name)
	}
	nodes := map[string]bool{}
	for _, n := range s.Nodes {
		nodes[n.Name] = true
	}
	for _, want := range []string{Grafana, Prometheus, "cadvisor", "node-exporter"} {
		if !nodes[want] {
			t.Errorf("platform has no %s node", want)
		}
	}
}

// The dashboard is hand-maintained JSON: catch the mistakes Grafana would only
// report at runtime (duplicate panel ids, panels without a datasource, unknown variables).
func TestDashboards(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "platform", "grafana", "dashboards", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no dashboards: %v", err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var d struct {
				UID        string `json:"uid"`
				Templating struct {
					List []struct {
						Name string `json:"name"`
					} `json:"list"`
				} `json:"templating"`
				Panels []struct {
					ID         int             `json:"id"`
					Type       string          `json:"type"`
					Title      string          `json:"title"`
					Datasource json.RawMessage `json:"datasource"`
					Targets    []struct {
						Expr string `json:"expr"`
					} `json:"targets"`
				} `json:"panels"`
			}
			if err := json.Unmarshal(data, &d); err != nil {
				t.Fatalf("invalid JSON: %v", err)
			}
			if d.UID == "" {
				t.Error("dashboard needs a fixed uid, so links keep working")
			}
			vars := map[string]bool{"__rate_interval": true, "__range": true, "__interval": true, "__auto": true}
			for _, v := range d.Templating.List {
				vars[v.Name] = true
			}
			ids := map[int]bool{}
			for _, p := range d.Panels {
				if ids[p.ID] {
					t.Errorf("duplicate panel id %d", p.ID)
				}
				ids[p.ID] = true
				if p.Type == "row" {
					continue
				}
				if len(p.Datasource) == 0 || len(p.Targets) == 0 {
					t.Errorf("panel %q has no datasource or no queries", p.Title)
				}
				for _, tg := range p.Targets {
					for _, word := range strings.FieldsFunc(tg.Expr, func(r rune) bool { return r != '$' && r != '_' && !isAlnum(r) }) {
						if strings.HasPrefix(word, "$") && !vars[word[1:]] {
							t.Errorf("panel %q uses undefined variable %s", p.Title, word)
						}
					}
				}
			}
		})
	}
}

func isAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

func TestDashboardURL(t *testing.T) {
	if got := DashboardURL("etl"); got != "http://localhost:3000/d/envforge-env?var-env=etl" {
		t.Errorf("DashboardURL = %q", got)
	}
}

func TestAgentSpec(t *testing.T) {
	s, err := AgentSpec("pi1", "192.168.1.10")
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "agents-pi1" || !IsAgentEnv(s.Name) || len(s.Nodes) != 1 {
		t.Fatalf("spec = %+v", s)
	}
	n := s.Nodes[0]
	if n.Host != "pi1" || n.Resources.Memory != AgentMemory || n.Entrypoint[0] != "/bin/sh" {
		t.Errorf("node = %+v", n)
	}
	cfg := n.Env["ENVFORGE_ALLOY_CONFIG"]
	for _, want := range []string{`url = "http://192.168.1.10:9090/api/v1/write"`, `url = "http://192.168.1.10:3100/loki/api/v1/push"`, `host = "pi1"`} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %s", want)
		}
	}
	if strings.Contains(cfg, "__HOST__") || strings.Contains(cfg, "__PUSH__") {
		t.Error("placeholders left in the config")
	}
	if AgentContainer("pi1") != "agents-pi1-alloy" {
		t.Errorf("container = %s", AgentContainer("pi1"))
	}
}
