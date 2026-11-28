package spec

import (
	"strings"
	"testing"
)

const validSpec = `
apiVersion: envforge/v1
name: hello
nodes:
  - name: server
    image: nginx:1.27-alpine
    resources: { cpus: 0.5, memory: 64Mi }
  - name: client
    image: alpine:3.20
    command: ["sleep", "infinity"]
    env: { TARGET: server }
`

func TestParseValid(t *testing.T) {
	s, err := Parse([]byte(validSpec))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.Name != "hello" || len(s.Nodes) != 2 {
		t.Fatalf("unexpected spec: %+v", s)
	}
	if got := s.Nodes[1].Env["TARGET"]; got != "server" {
		t.Errorf("env TARGET = %q, want server", got)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{"unknown field", "apiVersion: envforge/v1\nname: x\nnodez: []", "unknown field"},
		{"wrong apiVersion", "apiVersion: v2\nname: x\nnodes: [{name: a, image: i}]", "apiVersion"},
		{"bad env name", "apiVersion: envforge/v1\nname: Bad_Name\nnodes: [{name: a, image: i}]", "name: \"Bad_Name\""},
		{"no nodes", "apiVersion: envforge/v1\nname: x", "at least one node"},
		{"duplicate node", "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i}, {name: a, image: i}]", "duplicate"},
		{"missing image", "apiVersion: envforge/v1\nname: x\nnodes: [{name: a}]", "one of image, service or build is required"},
		{"image and service", "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, service: postgres}]", "mutually exclusive"},
		{"params without service", "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, params: {x: y}}]", "require a service"},
		{"bad memory", "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, resources: {memory: lots}}]", "resources.memory"},
		{"negative cpus", "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, resources: {cpus: -1}}]", "resources.cpus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseMemory(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"", 0, false},
		{"1024", 1024, false},
		{"64Mi", 64 << 20, false},
		{"1.5Gi", 3 << 29, false},
		{"512M", 512_000_000, false},
		{"2K", 2000, false},
		{"lots", 0, true},
		{"-1Mi", 0, true},
		{"Mi", 0, true},
	}
	for _, tt := range tests {
		got, err := ParseMemory(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParseMemory(%q) = %d, %v; want %d, err=%v", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}
