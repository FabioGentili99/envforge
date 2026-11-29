package spec

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func nodes(deps map[string][]string, order ...string) *Spec {
	s := &Spec{APIVersion: APIVersion, Name: "t"}
	for _, n := range order {
		s.Nodes = append(s.Nodes, Node{Name: n, Image: "img", DependsOn: deps[n]})
	}
	return s
}

func TestWaves(t *testing.T) {
	// app -> (api, cache), api -> db, worker -> db
	s := nodes(map[string][]string{
		"app":    {"api", "cache"},
		"api":    {"db"},
		"worker": {"db"},
	}, "app", "api", "cache", "db", "worker")

	got, err := s.Waves()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"cache", "db"}, {"api", "worker"}, {"app"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Waves() = %v, want %v", got, want)
	}
}

func TestWavesCycle(t *testing.T) {
	s := nodes(map[string][]string{"a": {"b"}, "b": {"c"}, "c": {"a"}, "d": {"a"}}, "d", "a", "b", "c")
	_, err := s.Waves()
	if err == nil || !strings.Contains(err.Error(), "a -> b -> c -> a") {
		t.Fatalf("error = %v, want cycle a -> b -> c -> a", err)
	}
}

func TestValidateDependsOn(t *testing.T) {
	tests := []struct {
		name    string
		deps    map[string][]string
		wantErr string
	}{
		{"unknown", map[string][]string{"a": {"ghost"}}, `unknown node "ghost"`},
		{"self", map[string][]string{"a": {"a"}}, "cannot depend on itself"},
		{"twice", map[string][]string{"a": {"b", "b"}}, "listed twice"},
		{"cycle", map[string][]string{"a": {"b"}, "b": {"a"}}, "dependency cycle"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := nodes(tt.deps, "a", "b").Validate()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestParsePort(t *testing.T) {
	tests := []struct {
		in      string
		want    PortMapping
		wantErr bool
	}{
		{"8080", PortMapping{"", 8080, 8080, "tcp"}, false},
		{"15432:5432", PortMapping{"", 15432, 5432, "tcp"}, false},
		{"127.0.0.1:8080:80", PortMapping{"127.0.0.1", 8080, 80, "tcp"}, false},
		{"53:53/udp", PortMapping{"", 53, 53, "udp"}, false},
		{"0", PortMapping{}, true},
		{"70000", PortMapping{}, true},
		{"80:http", PortMapping{}, true},
		{"localhost:80:80", PortMapping{}, true},
		{"80/sctp", PortMapping{}, true},
		{"1:2:3:4", PortMapping{}, true},
	}
	for _, tt := range tests {
		got, err := ParsePort(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParsePort(%q) = %+v, want error", tt.in, got)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("ParsePort(%q) = %+v, %v; want %+v", tt.in, got, err, tt.want)
		}
	}
}

func TestValidatePortConflict(t *testing.T) {
	s := nodes(nil, "a", "b")
	s.Nodes[0].Ports = []string{"8080:80"}
	s.Nodes[1].Ports = []string{"127.0.0.1:8080:9000"}
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "already published on host local by node a") {
		t.Fatalf("error = %v, want port conflict", err)
	}
	s.Nodes[1].Ports = []string{"8080/udp"} // different protocol is fine
	if err := s.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Ports are per host: the same port on two hosts is fine.
	s.Nodes[1].Ports, s.Nodes[1].Host = []string{"8080:80"}, "pi1"
	if err := s.Validate(); err != nil {
		t.Fatalf("same port on another host: %v", err)
	}
	s.Nodes[1].Host = "Pi_1"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), `host "Pi_1"`) {
		t.Errorf("invalid host name: %v", err)
	}
}

func TestParseHealthcheck(t *testing.T) {
	s, err := Parse([]byte(`
apiVersion: envforge/v1
name: hc
nodes:
  - name: db
    image: postgres:17-alpine
    healthcheck:
      cmd: pg_isready -h localhost
      interval: 1s
      startPeriod: 500ms
  - name: app
    image: alpine
    dependsOn: [db]
`))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Nodes[0].Healthcheck.WithDefaults()
	if h.Interval != time.Second || h.StartPeriod != 500*time.Millisecond || h.Timeout != DefaultHealthTimeout || h.Retries != DefaultHealthRetries {
		t.Errorf("healthcheck = %+v", h)
	}

	if _, err := Parse([]byte("apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, healthcheck: {interval: 1s}}]")); err == nil ||
		!strings.Contains(err.Error(), "healthcheck.cmd is required") {
		t.Errorf("error = %v, want missing cmd", err)
	}
}

func TestMetrics(t *testing.T) {
	s, err := Parse([]byte("apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, metrics: {port: 8000}}]"))
	if err != nil {
		t.Fatal(err)
	}
	if m := s.Nodes[0].Metrics; m.Port != 8000 || m.PathOrDefault() != "/metrics" {
		t.Errorf("metrics = %+v", m)
	}
	if c := s.Nodes[0].Clone(); c.Metrics == s.Nodes[0].Metrics {
		t.Error("Clone must copy metrics, not share the pointer")
	}
	for spec, want := range map[string]string{
		"{port: 0}":                   "metrics.port must be between 1 and 65535",
		"{port: 70000}":               "metrics.port must be between 1 and 65535",
		"{port: 9100, path: metrics}": `metrics.path "metrics" must start with /`,
	} {
		_, err := Parse([]byte("apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, metrics: " + spec + "}]"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("metrics %s: error = %v, want %q", spec, err, want)
		}
	}
}
