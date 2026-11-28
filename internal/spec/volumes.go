package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Mount types.
const (
	MountVolume = "volume" // named volume managed by envforge
	MountBind   = "bind"   // directory or file from the host
)

// VolumeMount is a parsed entry of Node.Volumes.
type VolumeMount struct {
	Type     string // MountVolume or MountBind
	Source   string // volume name, or absolute host path for binds
	Target   string // absolute path inside the container
	ReadOnly bool
}

var volumeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// ParseVolume parses "source:target[:ro|rw]".
//
// A source starting with ".", "/", "~" or a drive letter ("C:\") is a bind
// mount. Relative bind paths are resolved against baseDir (the spec's folder).
// Any other source is the name of a volume, e.g. "pgdata:/var/lib/postgresql/data".
func ParseVolume(raw, baseDir string) (VolumeMount, error) {
	var m VolumeMount

	// A Windows drive letter contains a colon, so split it off before splitting on ":".
	drive, rest := "", raw
	if hasDriveLetter(raw) {
		drive, rest = raw[:2], raw[2:]
	}
	parts := strings.Split(rest, ":")
	parts[0] = drive + parts[0]

	switch len(parts) {
	case 2:
	case 3:
		switch parts[2] {
		case "ro":
			m.ReadOnly = true
		case "rw":
		default:
			return m, fmt.Errorf("volume %q: mode must be ro or rw, got %q", raw, parts[2])
		}
	default:
		return m, fmt.Errorf("volume %q: expected source:target[:ro]", raw)
	}

	m.Source, m.Target = parts[0], parts[1]
	if !strings.HasPrefix(m.Target, "/") {
		return m, fmt.Errorf("volume %q: target %q must be an absolute container path", raw, m.Target)
	}

	if isHostPath(m.Source) {
		m.Type = MountBind
		m.Source = resolveHostPath(m.Source, baseDir)
		return m, nil
	}
	if !volumeName.MatchString(m.Source) {
		return m, fmt.Errorf("volume %q: invalid volume name %q (or use ./path for a host directory)", raw, m.Source)
	}
	m.Type = MountVolume
	return m, nil
}

// Mounts returns the parsed volumes of a node.
func (s *Spec) Mounts(n Node) ([]VolumeMount, error) {
	out := make([]VolumeMount, 0, len(n.Volumes))
	for _, raw := range n.Volumes {
		m, err := ParseVolume(raw, s.Dir)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// checkLocalPaths reports bind mounts and local build contexts whose host
// path doesn't exist. Docker would fail later with a less helpful message.
func (s *Spec) checkLocalPaths() error {
	var missing []string
	for _, n := range s.Nodes {
		if b := n.Build; b != nil && b.Path != "" {
			ctx := s.ContextDir(b)
			dockerfile := filepath.Join(ctx, filepath.FromSlash(cmpOr(b.Dockerfile, "Dockerfile")))
			if _, err := os.Stat(ctx); err != nil {
				missing = append(missing, fmt.Sprintf("node %s: build context %s does not exist", n.Name, ctx))
			} else if _, err := os.Stat(dockerfile); err != nil {
				missing = append(missing, fmt.Sprintf("node %s: %s does not exist", n.Name, dockerfile))
			}
		}
		mounts, err := s.Mounts(n)
		if err != nil {
			return err // already reported by Validate
		}
		for _, m := range mounts {
			if m.Type != MountBind || dockerHostPath(m.Source) {
				continue
			}
			if _, err := os.Stat(m.Source); err != nil {
				missing = append(missing, fmt.Sprintf("node %s: bind mount source %s does not exist", n.Name, m.Source))
			}
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s", strings.Join(missing, "\n"))
	}
	return nil
}

// dockerHostPath reports whether a bind source names a path on the Docker host
// that envforge can't check: on Windows, "/sys" or "/var/run/docker.sock" live
// inside the Docker Desktop VM, not on the machine running envforge.
func dockerHostPath(p string) bool {
	return runtime.GOOS == "windows" && strings.HasPrefix(p, "/")
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func hasDriveLetter(p string) bool {
	return len(p) >= 3 && (p[0]|0x20 >= 'a' && p[0]|0x20 <= 'z') && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func isHostPath(p string) bool {
	return strings.HasPrefix(p, ".") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || hasDriveLetter(p)
}

func resolveHostPath(p, baseDir string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	// "/..." is kept as-is: on Windows it is not "absolute" for filepath, but
	// Docker Desktop understands it (e.g. /run/desktop/mnt/host/c/...).
	if strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return p
	}
	return filepath.Clean(filepath.Join(baseDir, p))
}
