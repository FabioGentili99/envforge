package build

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestGitContext(t *testing.T) {
	tests := []struct{ url, ref, dir, want string }{
		{"https://github.com/u/r", "", "", "https://github.com/u/r.git"},
		{"https://github.com/u/r.git", "v1.2", "", "https://github.com/u/r.git#v1.2"},
		{"https://github.com/u/r/", "main", "services/api", "https://github.com/u/r.git#main:services/api"},
		{"https://github.com/u/r", "", `services\api\`, "https://github.com/u/r.git#:services/api"},
	}
	for _, tt := range tests {
		if got := GitContext(tt.url, tt.ref, tt.dir); got != tt.want {
			t.Errorf("GitContext(%q, %q, %q) = %q, want %q", tt.url, tt.ref, tt.dir, got, tt.want)
		}
	}
}

func TestArgsGit(t *testing.T) {
	got, err := Args(Request{
		Tag:        "envforge/etl-proc:latest",
		Labels:     map[string]string{"envforge.node": "proc", "envforge.env": "etl"},
		GitURL:     "https://github.com/u/r",
		Ref:        "main",
		Dir:        "proc",
		Dockerfile: "docker/Dockerfile.prod",
		Args:       map[string]string{"VERSION": "1", "APP": "x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"buildx", "build", "--load", "--progress=plain", "--tag", "envforge/etl-proc:latest",
		"--label", "envforge.env=etl", "--label", "envforge.node=proc",
		"--build-arg", "APP=x", "--build-arg", "VERSION=1",
		"--file", "docker/Dockerfile.prod",
		"https://github.com/u/r.git#main:proc",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Args =\n%q\nwant\n%q", got, want)
	}
}

func TestArgsLocal(t *testing.T) {
	ctx := filepath.Join(t.TempDir(), "api")
	got, err := Args(Request{Tag: "t:latest", ContextDir: ctx, Dockerfile: "build/Dockerfile"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"buildx", "build", "--load", "--progress=plain", "--tag", "t:latest",
		"--file", filepath.Join(ctx, "build", "Dockerfile"), ctx}
	if !slices.Equal(got, want) {
		t.Errorf("Args =\n%q\nwant\n%q", got, want)
	}
}

func TestArgsRequiresOneSource(t *testing.T) {
	if _, err := Args(Request{Tag: "t"}); err == nil {
		t.Error("expected error with no source")
	}
	if _, err := Args(Request{Tag: "t", GitURL: "https://x/y", ContextDir: "/tmp"}); err == nil {
		t.Error("expected error with two sources")
	}
}
