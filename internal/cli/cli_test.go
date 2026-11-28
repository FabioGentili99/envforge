package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.yaml")
	invalid := filepath.Join(dir, "invalid.yaml")
	writeFile(t, valid, "apiVersion: envforge/v1\nname: demo\nnodes:\n  - name: a\n    image: alpine:3.20\n")
	writeFile(t, invalid, "apiVersion: envforge/v1\nname: demo\nnodes: []\n")
	reserved := filepath.Join(dir, "reserved.yaml")
	writeFile(t, reserved, "apiVersion: envforge/v1\nname: platform\nnodes:\n  - name: a\n    image: alpine:3.20\n")

	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
	}{
		{"no args prints help", nil, 0, "Available Commands"},
		{"version", []string{"version"}, 0, "envforge dev"},
		{"unknown command", []string{"bogus"}, 1, `unknown command "bogus"`},
		{"validate ok", []string{"validate", "-f", valid}, 0, `environment "demo", 1 nodes`},
		{"validate error", []string{"validate", "-f", invalid}, 1, "at least one node"},
		{"reserved name", []string{"validate", "-f", reserved}, 1, "reserved for `envforge platform`"},
		{"validate missing file", []string{"validate", "-f", filepath.Join(dir, "nope.yaml")}, 1, "nope.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(tt.args, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if out := stdout.String() + stderr.String(); !strings.Contains(out, tt.wantOut) {
				t.Errorf("output %q does not contain %q", out, tt.wantOut)
			}
		})
	}
}

// Every example must pass full validation: catalog expansion, local paths, variables.
func TestExamplesValidate(t *testing.T) {
	specs, err := filepath.Glob(filepath.Join("..", "..", "examples", "*", "envforge.yaml"))
	if err != nil || len(specs) == 0 {
		t.Fatalf("no examples found: %v", err)
	}
	for _, spec := range specs {
		t.Run(filepath.Base(filepath.Dir(spec)), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run([]string{"validate", "-f", spec}, &stdout, &stderr); code != 0 {
				t.Errorf("validate failed (exit %d):\n%s%s", code, stdout.String(), stderr.String())
			}
		})
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
