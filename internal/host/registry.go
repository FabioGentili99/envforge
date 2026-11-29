package host

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

// Local is the name of the machine running envforge (Docker Desktop on the
// development PC). It is always present and is not stored in the registry.
const Local = "local"

// DefaultReserve is the memory kept free for the OS and the host agents on a
// remote host when placing nodes (ADR-0016: about 300 MB on a Raspberry Pi 3B).
const DefaultReserve = "300Mi"

// RegistryFile is the hosts file in ENVFORGE_HOME (ADR-0037).
const RegistryFile = "hosts.yaml"

// Host is a remote Docker host reached over SSH (ADR-0008).
type Host struct {
	Name string `yaml:"name"`
	// SSH lists ways to reach the host, "user@address[:port]", tried in order:
	// e.g. the Ethernet address first and the Wi-Fi one as a fallback.
	SSH []string `yaml:"ssh"`
	// IdentityFile is a private key for ssh -i (default: your ssh config/agent).
	IdentityFile string `yaml:"identityFile,omitempty"`
	// Reserve is memory kept free for the OS and agents (default 300Mi).
	Reserve string `yaml:"reserve,omitempty"`
	// Address is where other hosts reach this host's published ports
	// (default: the address of the ssh target that answered, resolved to an IP).
	Address string `yaml:"address,omitempty"`
}

// Registry is the content of hosts.yaml.
type Registry struct {
	// LocalAddress is where remote hosts reach the published ports of this
	// machine (default: the local IP of the route towards each remote host).
	LocalAddress string `yaml:"localAddress,omitempty"`
	Hosts        []Host `yaml:"hosts"`

	path string
}

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
var sshTarget = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._:-]+$|^[A-Za-z0-9._-]+@\[[0-9a-fA-F:]+\](:[0-9]+)?$`)

// RegistryPath returns <home>/hosts.yaml.
func RegistryPath(home string) string { return filepath.Join(home, RegistryFile) }

// LoadRegistry reads the hosts file; a missing file is an empty registry.
func LoadRegistry(path string) (*Registry, error) {
	r := &Registry{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.UnmarshalWithOptions(data, r, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("%s: %s", path, yaml.FormatError(err, false, true))
	}
	for _, h := range r.Hosts {
		if err := h.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return r, nil
}

// Save writes the hosts file, with a header explaining it.
func (r *Registry) Save() error {
	data, err := yaml.Marshal(r)
	if err != nil {
		return err
	}
	header := "# Remote Docker hosts of envforge (ADR-0037). Managed by `envforge host add/remove`,\n" +
		"# safe to edit by hand: e.g. reorder `ssh` to prefer Ethernet over Wi-Fi.\n"
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(r.path, append([]byte(header), data...), 0o644)
}

// Get returns a host by name.
func (r *Registry) Get(name string) (Host, bool) {
	i := slices.IndexFunc(r.Hosts, func(h Host) bool { return h.Name == name })
	if i < 0 {
		return Host{}, false
	}
	return r.Hosts[i], true
}

// Add adds or replaces a host.
func (r *Registry) Add(h Host) error {
	if err := h.Validate(); err != nil {
		return err
	}
	if i := slices.IndexFunc(r.Hosts, func(x Host) bool { return x.Name == h.Name }); i >= 0 {
		r.Hosts[i] = h
		return nil
	}
	r.Hosts = append(r.Hosts, h)
	return nil
}

// Remove deletes a host; it reports whether it existed.
func (r *Registry) Remove(name string) bool {
	n := len(r.Hosts)
	r.Hosts = slices.DeleteFunc(r.Hosts, func(h Host) bool { return h.Name == name })
	return len(r.Hosts) < n
}

// Names returns the registered host names, in file order.
func (r *Registry) Names() []string {
	out := make([]string, len(r.Hosts))
	for i, h := range r.Hosts {
		out[i] = h.Name
	}
	return out
}

// Validate checks a host's fields.
func (h Host) Validate() error {
	var errs []string
	switch {
	case h.Name == Local:
		errs = append(errs, fmt.Sprintf("%q is the machine running envforge and can't be added", Local))
	case !hostName.MatchString(h.Name):
		errs = append(errs, fmt.Sprintf("host name %q: use lowercase letters, digits and dashes (max 32)", h.Name))
	}
	if len(h.SSH) == 0 {
		errs = append(errs, fmt.Sprintf("host %s: at least one ssh target (user@address) is required", h.Name))
	}
	for _, t := range h.SSH {
		if !sshTarget.MatchString(t) {
			errs = append(errs, fmt.Sprintf("host %s: ssh target %q: use user@address or user@address:port", h.Name, t))
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// ReserveOrDefault returns the memory reserve.
func (h Host) ReserveOrDefault() string {
	if h.Reserve == "" {
		return DefaultReserve
	}
	return h.Reserve
}

// Target is a parsed ssh target.
type Target struct {
	User, Address string
	Port          int // 0 = ssh default
}

// ParseTarget parses "user@address[:port]" (IPv6 addresses in brackets).
func ParseTarget(s string) (Target, error) {
	user, rest, ok := strings.Cut(s, "@")
	if !ok || user == "" || rest == "" {
		return Target{}, fmt.Errorf("ssh target %q: use user@address[:port]", s)
	}
	t := Target{User: user, Address: rest}
	if strings.HasPrefix(rest, "[") { // [ipv6]:port
		end := strings.Index(rest, "]")
		if end < 0 {
			return Target{}, fmt.Errorf("ssh target %q: unclosed [", s)
		}
		t.Address = rest[1:end]
		rest = rest[end+1:]
		if rest == "" {
			return t, nil
		}
		if !strings.HasPrefix(rest, ":") {
			return Target{}, fmt.Errorf("ssh target %q: expected :port after ]", s)
		}
		return t, t.setPort(s, rest[1:])
	}
	if addr, port, ok := strings.Cut(rest, ":"); ok {
		t.Address = addr
		return t, t.setPort(s, port)
	}
	return t, nil
}

func (t *Target) setPort(s, p string) error {
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("ssh target %q: invalid port %q", s, p)
	}
	t.Port = n
	return nil
}
