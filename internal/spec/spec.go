package spec

// APIVersion is the only spec version understood by this release.
const APIVersion = "envforge/v1"

// DefaultFile is the file name looked up when no -f flag is given.
const DefaultFile = "envforge.yaml"

// Spec is the root of an envforge.yaml file.
//
// Phase 0 supports only the fields below. The remaining fields from
// docs/architecture.md (hosts, build, service, depends_on, ports, ...) are
// added in Phase 1.
type Spec struct {
	APIVersion string `yaml:"apiVersion"`
	Name       string `yaml:"name"`
	Nodes      []Node `yaml:"nodes"`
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
}

// Resources are cgroup limits for a node. Zero values mean "unlimited".
type Resources struct {
	// CPUs is a fraction of host CPUs, e.g. 0.5 or 2.
	CPUs float64 `yaml:"cpus"`
	// Memory uses Kubernetes-style units, e.g. "256Mi", "1Gi", "512M".
	Memory string `yaml:"memory"`
}
