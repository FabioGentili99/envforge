package host

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseTarget(t *testing.T) {
	tests := map[string]Target{
		"pi@192.168.1.60":      {User: "pi", Address: "192.168.1.60"},
		"pi@raspberrypi.local": {User: "pi", Address: "raspberrypi.local"},
		"root@localhost:2222":  {User: "root", Address: "localhost", Port: 2222},
		"pi@[fe80::1]:22":      {User: "pi", Address: "fe80::1", Port: 22},
		"pi@[fe80::1]":         {User: "pi", Address: "fe80::1"},
	}
	for in, want := range tests {
		got, err := ParseTarget(in)
		if err != nil || got != want {
			t.Errorf("ParseTarget(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"192.168.1.60", "@host", "pi@", "pi@host:0", "pi@host:abc", "pi@[fe80::1"} {
		if _, err := ParseTarget(bad); err == nil {
			t.Errorf("ParseTarget(%q): want an error", bad)
		}
	}
}

func TestSSHArgs(t *testing.T) {
	args := SSHArgs(Target{User: "pi", Address: "pi1.lan", Port: 2222}, "/keys/id")
	line := strings.Join(args, " ")
	for _, want := range []string{"BatchMode=yes", "StrictHostKeyChecking=accept-new", "-p 2222", "-i /keys/id", "pi@pi1.lan -- docker system dial-stdio"} {
		if !strings.Contains(line, want) {
			t.Errorf("ssh args %q lack %q", line, want)
		}
	}
	if slices.Contains(SSHArgs(Target{User: "pi", Address: "a"}, ""), "-p") {
		t.Error("no -p without a port")
	}
}

func TestRegistryRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "home", RegistryFile)
	r, err := LoadRegistry(path)
	if err != nil || len(r.Hosts) != 0 {
		t.Fatalf("missing file must be an empty registry: %v %v", r, err)
	}
	if err := r.Add(Host{Name: "pi1", SSH: []string{"pi@192.168.1.61", "pi@192.168.1.60"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(Host{Name: "pi2", SSH: []string{"pi@pi2.local"}, Reserve: "200Mi"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# Remote Docker hosts") {
		t.Errorf("the file should explain itself:\n%s", data)
	}

	r2, err := LoadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	pi1, ok := r2.Get("pi1")
	if !ok || !slices.Equal(pi1.SSH, []string{"pi@192.168.1.61", "pi@192.168.1.60"}) || pi1.ReserveOrDefault() != DefaultReserve {
		t.Errorf("pi1 = %+v", pi1)
	}
	if pi2, _ := r2.Get("pi2"); pi2.ReserveOrDefault() != "200Mi" {
		t.Errorf("pi2 reserve = %q", pi2.ReserveOrDefault())
	}

	// Adding a host with an existing name replaces it (e.g. to switch to Ethernet).
	_ = r2.Add(Host{Name: "pi1", SSH: []string{"pi@192.168.1.61"}})
	if len(r2.Hosts) != 2 {
		t.Errorf("replace must not duplicate: %v", r2.Names())
	}
	if !r2.Remove("pi2") || r2.Remove("pi2") {
		t.Error("Remove must report whether the host existed")
	}
}

func TestHostValidation(t *testing.T) {
	bad := []Host{
		{Name: "local", SSH: []string{"pi@a"}},
		{Name: "Pi_1", SSH: []string{"pi@a"}},
		{Name: "pi1"},
		{Name: "pi1", SSH: []string{"192.168.1.60"}},
	}
	for _, h := range bad {
		if err := h.Validate(); err == nil {
			t.Errorf("%+v: want an error", h)
		}
	}
	path := filepath.Join(t.TempDir(), RegistryFile)
	if err := os.WriteFile(path, []byte("hosts:\n  - name: pi1\n    ssh: [pi@a]\n    sshh: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRegistry(path); err == nil {
		t.Error("unknown fields in hosts.yaml must be rejected")
	}
}

func TestFacts(t *testing.T) {
	pi := Facts{Arch: "aarch64", Memory: 906 << 20, CgroupVersion: "2"}
	if pi.Platform() != "linux/arm64" {
		t.Errorf("platform = %s", pi.Platform())
	}
	w := strings.Join(pi.Warnings(), "\n")
	if !strings.Contains(w, "--neighbor") || !strings.Contains(w, "less than 2 GiB") {
		t.Errorf("a Pi 3B on Bookworm should get the cgroup v2 and memory warnings:\n%s", w)
	}
	if (Facts{Arch: "x86_64", Memory: 16 << 30, CgroupVersion: "1"}).Warnings() != nil {
		t.Error("a big amd64 host has nothing to warn about")
	}
	if (Facts{Arch: "armv7l"}).Platform() != "linux/arm/v7" {
		t.Error("armv7l maps to linux/arm/v7")
	}
}

func TestExecArgsQuoteTheRemoteCommand(t *testing.T) {
	args := ExecArgs(Target{User: "pi", Address: "pi1"}, "", true, []string{"docker", "exec", "-it", "edge-sensor", "sh", "-c", `echo "I am $ENVFORGE_HOST"; it's`})
	last := args[len(args)-1]
	want := `docker exec -it edge-sensor sh -c 'echo "I am $ENVFORGE_HOST"; it'\''s'`
	if last != want {
		t.Errorf("remote command = %s\nwant             %s", last, want)
	}
	if !slices.Contains(args, "-t") || slices.Contains(args, "-T") {
		t.Errorf("tty requested: %v", args)
	}
	if shellQuote("") != "''" {
		t.Error("an empty argument must survive as ''")
	}
}

func TestMemoryLimitWarning(t *testing.T) {
	w := strings.Join(Facts{Arch: "aarch64", Memory: 4 << 30, CgroupVersion: "2", NoMemoryLimit: true}.Warnings(), "\n")
	if !strings.Contains(w, "cgroup_enable=memory") {
		t.Errorf("warnings %q lack the memory cgroup fix", w)
	}
}
