package spec

import (
	"maps"
	"path/filepath"
	"slices"
	"time"
)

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
	Name string `yaml:"name,omitempty"`
	// Image is the container image reference, e.g. "nginx:1.27-alpine".
	// Mutually exclusive with Service.
	Image string `yaml:"image,omitempty"`
	// Service names a catalog template (e.g. "postgres") that provides the
	// image, environment, health check and volumes. Fields set on the node
	// override the template's (ADR-0024).
	Service string `yaml:"service,omitempty"`
	// Version selects the service version (default: the template's).
	Version string `yaml:"version,omitempty"`
	// Params are the template's parameters, e.g. {database: analytics}.
	Params map[string]string `yaml:"params,omitempty"`
	// Build builds the node's image from a git repository or a local folder.
	// Mutually exclusive with Image and Service (ADR-0025).
	Build *Build `yaml:"build,omitempty"`
	// Origin records the catalog service a node was expanded from, e.g.
	// "postgres 17". Set by the catalog, not part of the YAML.
	Origin string `yaml:"-"`
	// Entrypoint overrides the image's entrypoint, e.g. [sh, -c] for images
	// whose entrypoint is the program itself.
	Entrypoint []string `yaml:"entrypoint,omitempty"`
	// Command overrides the image's default command (the entrypoint's arguments).
	Command []string `yaml:"command,omitempty"`
	// Env holds environment variables passed to the container.
	Env map[string]string `yaml:"env,omitempty"`
	// Resources limits CPU and memory.
	Resources Resources `yaml:"resources,omitempty"`
	// DependsOn lists nodes that must be ready before this one starts.
	DependsOn []string `yaml:"dependsOn,omitempty"`
	// Ports publishes container ports on the host: "8080", "8080:80",
	// "127.0.0.1:8080:80", optionally suffixed with "/udp".
	Ports []string `yaml:"ports,omitempty"`
	// Volumes mounts named volumes or host paths: "pgdata:/var/lib/postgresql/data",
	// "./init:/docker-entrypoint-initdb.d:ro". Named volumes survive `down` (ADR-0023).
	Volumes []string `yaml:"volumes,omitempty"`
	// Healthcheck defines when the node counts as ready. Without it, a node is
	// ready as soon as it is running (or healthy, if its image has a HEALTHCHECK).
	Healthcheck *Healthcheck `yaml:"healthcheck,omitempty"`
	// Host places the node on a registered remote host (envforge host add), e.g.
	// a Raspberry Pi. Default: "local", the machine running envforge (ADR-0038).
	Host string `yaml:"host,omitempty"`
	// Metrics declares a Prometheus endpoint served by the node. With the
	// platform running, it is scraped automatically (ADR-0031).
	Metrics *Metrics `yaml:"metrics,omitempty"`
}

// LocalHost is the host name of the machine running envforge.
const LocalHost = "local"

// HostName returns the node's host, "local" by default.
func (n Node) HostName() string {
	if n.Host == "" {
		return LocalHost
	}
	return n.Host
}

// Remote reports whether the node runs on a remote host.
func (n Node) Remote() bool { return n.HostName() != LocalHost }

// Metrics is a Prometheus endpoint inside a node.
type Metrics struct {
	// Port is the container port serving the metrics.
	Port int `yaml:"port,omitempty"`
	// Path is the HTTP path (default /metrics).
	Path string `yaml:"path,omitempty"`
}

// DefaultMetricsPath is the conventional Prometheus endpoint.
const DefaultMetricsPath = "/metrics"

// PathOrDefault returns the metrics path, defaulting to /metrics.
func (m Metrics) PathOrDefault() string {
	if m.Path == "" {
		return DefaultMetricsPath
	}
	return m.Path
}

// Clone returns a deep copy of the node, so templates can be reused safely.
func (n Node) Clone() Node {
	c := n
	c.Command = slices.Clone(n.Command)
	c.Entrypoint = slices.Clone(n.Entrypoint)
	c.Env = maps.Clone(n.Env)
	c.Params = maps.Clone(n.Params)
	c.DependsOn = slices.Clone(n.DependsOn)
	c.Ports = slices.Clone(n.Ports)
	c.Volumes = slices.Clone(n.Volumes)
	if n.Healthcheck != nil {
		h := *n.Healthcheck
		c.Healthcheck = &h
	}
	if n.Metrics != nil {
		m := *n.Metrics
		c.Metrics = &m
	}
	if n.Build != nil {
		b := *n.Build
		b.Args = maps.Clone(n.Build.Args)
		c.Build = &b
	}
	return c
}

// Build describes how to build a node's image. Exactly one of Git or Path is set.
type Build struct {
	// Git is a public repository URL, e.g. https://github.com/user/repo.
	Git string `yaml:"git,omitempty"`
	// Ref is a branch, tag or commit (default: the repository's default branch).
	Ref string `yaml:"ref,omitempty"`
	// Path is a local folder, relative to the spec file.
	Path string `yaml:"path,omitempty"`
	// Dir is the build context inside the repository or folder (default: its root).
	Dir string `yaml:"dir,omitempty"`
	// Dockerfile is relative to the build context (default: Dockerfile).
	Dockerfile string `yaml:"dockerfile,omitempty"`
	// Args are build arguments (Dockerfile ARG).
	Args map[string]string `yaml:"args,omitempty"`
}

// BuiltImage is the tag given to the image built for a node.
func BuiltImage(env, node string) string { return "envforge/" + env + "-" + node + ":latest" }

// ImageRef returns the image a node runs: its image, or the one built for it.
func (s *Spec) ImageRef(n Node) string {
	if n.Build != nil {
		return BuiltImage(s.Name, n.Name)
	}
	return n.Image
}

// ContextDir returns the absolute local build context of a path build.
func (s *Spec) ContextDir(b *Build) string {
	return filepath.Join(resolveHostPath(b.Path, s.Dir), filepath.FromSlash(b.Dir))
}

// Resources are cgroup limits for a node. Zero values mean "unlimited".
type Resources struct {
	// CPUs is a fraction of host CPUs, e.g. 0.5 or 2.
	CPUs float64 `yaml:"cpus,omitempty"`
	// Memory uses Kubernetes-style units, e.g. "256Mi", "1Gi", "512M".
	Memory string `yaml:"memory,omitempty"`
}

// Healthcheck is a command run periodically inside the node by Docker.
// Exit code 0 means healthy.
type Healthcheck struct {
	// Cmd is run with /bin/sh -c, e.g. "pg_isready -h localhost".
	Cmd string `yaml:"cmd,omitempty"`
	// Interval between checks (default 2s).
	Interval time.Duration `yaml:"interval,omitempty"`
	// Timeout of a single check (default 5s).
	Timeout time.Duration `yaml:"timeout,omitempty"`
	// Retries is the number of consecutive failures before the node is unhealthy (default 30).
	Retries int `yaml:"retries,omitempty"`
	// StartPeriod is a grace period during which failures don't count (default 0).
	StartPeriod time.Duration `yaml:"startPeriod,omitempty"`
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
