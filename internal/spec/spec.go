package spec

import "time"

// APIVersion is the only spec version understood by this release.
const APIVersion = "envforge/v1"

// DefaultFile is the file name looked up when no -f flag is given.
const DefaultFile = "envforge.yaml"

// Spec is the root of an envforge.yaml file.
// Field names are camelCase, like apiVersion (ADR-0019).
type Spec struct {
	APIVersion string `yaml:"apiVersion"`
	Name       string `yaml:"name"`
	Nodes      []Node `yaml:"nodes"`

	// Dir is the folder containing the spec file. Relative bind mounts are
	// resolved against it. Not part of the YAML.
	Dir string `yaml:"-"`
}

// Node is a single container in the environment.
type Node struct {
	// Name is the node's DNS name inside the environment network.
	Name string `yaml:"name"`
	// Image is the container image reference, e.g. "nginx:1.27-alpine".
	Image string `yaml:"image"`
	// Command overrides the image's default command.
	Command []string `yaml:"command"`
	// Env holds environment variables passed to the container.
	Env map[string]string `yaml:"env"`
	// Resources limits CPU and memory.
	Resources Resources `yaml:"resources"`
	// DependsOn lists nodes that must be ready before this one starts.
	DependsOn []string `yaml:"dependsOn"`
	// Ports publishes container ports on the host: "8080", "8080:80",
	// "127.0.0.1:8080:80", optionally suffixed with "/udp".
	Ports []string `yaml:"ports"`
	// Volumes mounts named volumes or host paths: "pgdata:/var/lib/postgresql/data",
	// "./init:/docker-entrypoint-initdb.d:ro". Named volumes survive `down` (ADR-0023).
	Volumes []string `yaml:"volumes"`
	// Healthcheck defines when the node counts as ready. Without it, a node is
	// ready as soon as it is running (or healthy, if its image has a HEALTHCHECK).
	Healthcheck *Healthcheck `yaml:"healthcheck"`
}

// Resources are cgroup limits for a node. Zero values mean "unlimited".
type Resources struct {
	// CPUs is a fraction of host CPUs, e.g. 0.5 or 2.
	CPUs float64 `yaml:"cpus"`
	// Memory uses Kubernetes-style units, e.g. "256Mi", "1Gi", "512M".
	Memory string `yaml:"memory"`
}

// Healthcheck is a command run periodically inside the node by Docker.
// Exit code 0 means healthy.
type Healthcheck struct {
	// Cmd is run with /bin/sh -c, e.g. "pg_isready -h localhost".
	Cmd string `yaml:"cmd"`
	// Interval between checks (default 2s).
	Interval time.Duration `yaml:"interval"`
	// Timeout of a single check (default 5s).
	Timeout time.Duration `yaml:"timeout"`
	// Retries is the number of consecutive failures before the node is unhealthy (default 30).
	Retries int `yaml:"retries"`
	// StartPeriod is a grace period during which failures don't count (default 0).
	StartPeriod time.Duration `yaml:"startPeriod"`
}

// Healthcheck defaults. They are faster than Docker's (30s interval), because
// envforge waits on health before starting dependent nodes.
const (
	DefaultHealthInterval = 2 * time.Second
	DefaultHealthTimeout  = 5 * time.Second
	DefaultHealthRetries  = 30
)

// WithDefaults returns a copy of h with zero fields set to their defaults.
func (h Healthcheck) WithDefaults() Healthcheck {
	if h.Interval == 0 {
		h.Interval = DefaultHealthInterval
	}
	if h.Timeout == 0 {
		h.Timeout = DefaultHealthTimeout
	}
	if h.Retries == 0 {
		h.Retries = DefaultHealthRetries
	}
	return h
}
