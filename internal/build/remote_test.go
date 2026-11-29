package build

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRemoteArgs(t *testing.T) {
	r := Request{Tag: "envforge/edge-sensor:latest", ContextDir: "/ignored/locally", Dockerfile: "docker/Dockerfile",
		Labels: map[string]string{"envforge.env": "edge"}, Args: map[string]string{"V": "1"}}

	bx, err := RemoteArgs(r, true)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(bx, " ")
	want := "buildx build --load --progress=plain --tag envforge/edge-sensor:latest --label envforge.env=edge --build-arg V=1 --file docker/Dockerfile -"
	if got != want {
		t.Errorf("buildx args:\n got  %s\n want %s", got, want)
	}

	legacy, _ := RemoteArgs(r, false)
	if legacy[0] != "build" || slices.Contains(legacy, "--load") || legacy[len(legacy)-1] != "-" {
		t.Errorf("legacy args = %v: plain docker build, context on stdin", legacy)
	}

	git, _ := RemoteArgs(Request{Tag: "t", GitURL: "https://github.com/x/y", Ref: "main"}, true)
	if git[len(git)-1] != "https://github.com/x/y.git#main" {
		t.Errorf("git context = %s: the host fetches the repository itself", git[len(git)-1])
	}
	if _, err := RemoteArgs(Request{Tag: "t"}, true); err == nil {
		t.Error("a request without context must be rejected")
	}
}

func TestWriteContextHonoursDockerignore(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"Dockerfile":          "FROM alpine",
		".dockerignore":       "*.log\n__pycache__\nsecrets/\n!secrets/public.txt\n",
		"app.py":              "print('hi')",
		"run.sh":              "#!/bin/sh",
		"debug.log":           "noise",
		"__pycache__/app.pyc": "bytecode",
		"secrets/key.pem":     "private",
		"secrets/public.txt":  "ok",
		"pkg/sub/module.py":   "x = 1",
	}
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	if err := WriteContext(&buf, dir); err != nil {
		t.Fatal(err)
	}
	got := map[string]*tar.Header{}
	tr := tar.NewReader(&buf)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got[h.Name] = h
	}

	for _, want := range []string{"Dockerfile", ".dockerignore", "app.py", "run.sh", "pkg/sub/module.py", "secrets/public.txt"} {
		if got[want] == nil {
			t.Errorf("%s missing from the context", want)
		}
	}
	for _, unwanted := range []string{"debug.log", "__pycache__/app.pyc", "secrets/key.pem"} {
		if got[unwanted] != nil {
			t.Errorf("%s must be excluded by .dockerignore", unwanted)
		}
	}
	if got["run.sh"].Mode != 0o755 || got["app.py"].Mode != 0o644 {
		t.Errorf("modes: run.sh %o, app.py %o (scripts must stay runnable when built from Windows)", got["run.sh"].Mode, got["app.py"].Mode)
	}
	for name, h := range got {
		if strings.Contains(name, `\`) {
			t.Errorf("tar names use forward slashes, got %q", name)
		}
		if h.Uid != 0 || h.Uname != "" {
			t.Errorf("%s keeps the local owner: %d %q", name, h.Uid, h.Uname)
		}
	}
}
