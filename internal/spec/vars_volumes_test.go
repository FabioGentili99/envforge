package spec

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func lookupFrom(m map[string]string) LookupFunc {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestInterpolate(t *testing.T) {
	vars := map[string]string{"PG_PASSWORD": "s3cr3t: #x", "TAG": "17-alpine", "EMPTY": ""}
	s, err := ParseWith([]byte(`
apiVersion: envforge/v1
name: vars
nodes:
  - name: db
    image: postgres:${TAG}
    env:
      POSTGRES_PASSWORD: ${PG_PASSWORD}
      MODE: ${MODE:-dev}
      BLANK: ${EMPTY:-fallback}
    command: [sh, -c, 'echo $HOME $(date) $${NOT_A_VAR}']
`), ".", lookupFrom(vars))
	if err != nil {
		t.Fatal(err)
	}
	n := s.Nodes[0]
	checks := map[string]string{
		"image":    n.Image,
		"password": n.Env["POSTGRES_PASSWORD"],
		"default":  n.Env["MODE"],
		"empty":    n.Env["BLANK"],
		"command":  n.Command[2],
	}
	want := map[string]string{
		"image":    "postgres:17-alpine",
		"password": "s3cr3t: #x", // YAML-special characters are safe: substitution happens after parsing
		"default":  "dev",
		"empty":    "fallback",
		"command":  "echo $HOME $(date) ${NOT_A_VAR}", // bare $VAR and $(...) untouched; $${ escapes
	}
	for k, w := range want {
		if checks[k] != w {
			t.Errorf("%s = %q, want %q", k, checks[k], w)
		}
	}
}

func TestInterpolateErrors(t *testing.T) {
	_, err := ParseWith([]byte(`
apiVersion: envforge/v1
name: vars
nodes:
  - name: db
    image: postgres
    env: { A: "${MISSING}", B: "${bad-name}", C: "${OPEN" }
`), ".", lookupFrom(nil))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{
		"nodes[0].env.A: variable MISSING is not set",
		"nodes[0].env.B: invalid variable reference ${bad-name}",
		"nodes[0].env.C: unterminated ${",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q:\n%v", want, err)
		}
	}
}

func TestParseDotEnv(t *testing.T) {
	vars, err := ParseDotEnv(strings.NewReader(`
# comment
PLAIN=value
export EXPORTED=yes
SPACED = padded   # inline comment
DOUBLE="line1\nline2 # not a comment"
SINGLE='raw \n $x'
EMPTY=
`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"PLAIN": "value", "EXPORTED": "yes", "SPACED": "padded",
		"DOUBLE": "line1\nline2 # not a comment", "SINGLE": `raw \n $x`, "EMPTY": "",
	}
	for k, w := range want {
		if vars[k] != w {
			t.Errorf("%s = %q, want %q", k, vars[k], w)
		}
	}
	if _, err := ParseDotEnv(strings.NewReader("NOT A VALID LINE")); err == nil {
		t.Error("expected error for invalid line")
	}
}

func TestLoadUsesDotEnvAndShellWins(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, ".env"), "IMG=from-dotenv\nTAG=from-dotenv\n")
	writeTestFile(t, filepath.Join(dir, "envforge.yaml"), "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: \"${IMG}:${TAG}\"}]\n")
	t.Setenv("TAG", "from-shell")

	s, err := Load(filepath.Join(dir, "envforge.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Nodes[0].Image != "from-dotenv:from-shell" {
		t.Errorf("image = %q, want from-dotenv:from-shell", s.Nodes[0].Image)
	}
	if s.Dir != dir {
		t.Errorf("Dir = %q, want %q", s.Dir, dir)
	}
}

func TestParseVolume(t *testing.T) {
	base := filepath.Join(string(filepath.Separator)+"proj", "env")
	tests := []struct {
		in      string
		want    VolumeMount
		wantErr string
	}{
		{"pgdata:/var/lib/postgresql/data", VolumeMount{MountVolume, "pgdata", "/var/lib/postgresql/data", false}, ""},
		{"./init:/docker-entrypoint-initdb.d:ro", VolumeMount{MountBind, filepath.Join(base, "init"), "/docker-entrypoint-initdb.d", true}, ""},
		{"../shared:/data:rw", VolumeMount{MountBind, filepath.Join(filepath.Dir(base), "shared"), "/data", false}, ""},
		{"/srv/data:/data", VolumeMount{MountBind, "/srv/data", "/data", false}, ""},
		{`C:\Users\me\data:/data:ro`, VolumeMount{MountBind, `C:\Users\me\data`, "/data", true}, ""},
		{"data:relative", VolumeMount{}, "must be an absolute container path"},
		{"data:/x:rx", VolumeMount{}, "mode must be ro or rw"},
		{"bad name:/x", VolumeMount{}, "invalid volume name"},
		{"justone", VolumeMount{}, "expected source:target"},
	}
	for _, tt := range tests {
		got, err := ParseVolume(tt.in, base)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ParseVolume(%q) error = %v, want %q", tt.in, err, tt.wantErr)
			}
			continue
		}
		if tt.in[0] == 'C' && runtime.GOOS != "windows" {
			got.Source = tt.want.Source // drive paths are only "absolute" on Windows
		}
		if err != nil || got != tt.want {
			t.Errorf("ParseVolume(%q) = %+v, %v; want %+v", tt.in, got, err, tt.want)
		}
	}
}

func TestValidateVolumes(t *testing.T) {
	_, err := Parse([]byte("apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, volumes: [\"d1:/data\", \"d2:/data\"]}]"))
	if err == nil || !strings.Contains(err.Error(), "/data is mounted twice") {
		t.Errorf("error = %v, want duplicate target", err)
	}
}

func TestLoadRejectsMissingBindSource(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "envforge.yaml"), "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, volumes: [\"./nope:/data\"]}]\n")
	_, err := Load(filepath.Join(dir, "envforge.yaml"))
	if err == nil || !strings.Contains(err.Error(), "bind mount source") {
		t.Errorf("error = %v, want missing bind source", err)
	}
}

// On Windows, "/..." sources live in the Docker Desktop VM and can't be checked.
func TestLoadSkipsDockerHostPathsOnWindows(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "envforge.yaml"), "apiVersion: envforge/v1\nname: x\nnodes: [{name: a, image: i, volumes: [\"/envforge-test-missing:/data:ro\"]}]\n")
	_, err := Load(filepath.Join(dir, "envforge.yaml"))
	if runtime.GOOS == "windows" && err != nil {
		t.Errorf("Windows: /... must not be checked locally, got %v", err)
	}
	if runtime.GOOS != "windows" && (err == nil || !strings.Contains(err.Error(), "bind mount source")) {
		t.Errorf("error = %v, want missing bind source", err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
