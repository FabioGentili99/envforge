// Package labels defines the Docker labels envforge puts on every resource it
// creates. Labels are the ground truth for live state (ADR-0013): any resource
// carrying them can be found, reported and cleaned up.
package labels

import "github.com/moby/moby/client"

const (
	// Managed marks a resource as created by envforge.
	Managed = "envforge.managed"
	// Env holds the environment name.
	Env = "envforge.env"
	// Node holds the node name (containers only).
	Node = "envforge.node"
	// Host holds the host a container runs on ("local" or a registered remote host).
	Host = "envforge.host"
	// DependsOn holds the comma-separated dependencies of a node (containers
	// only), so `down` can stop dependents first without the spec.
	DependsOn = "envforge.depends-on"
	// MetricsPort and MetricsPath describe a node's Prometheus endpoint. The
	// platform's Alloy discovers and scrapes containers carrying them (ADR-0031).
	MetricsPort = "envforge.metrics.port"
	// MetricsPath is the HTTP path of the endpoint (see MetricsPort).
	MetricsPath = "envforge.metrics.path"

	// Chaos marks a fault's helper container (ADR-0034) and holds the fault
	// kind. Helpers have no Node label: they are not nodes of the environment.
	Chaos = "envforge.chaos"
	// ChaosTarget is the node the fault applies to.
	ChaosTarget = "envforge.chaos.target"
	// ChaosSpec describes the fault for humans, e.g. "+200ms ±50ms".
	ChaosSpec = "envforge.chaos.spec"
	// ChaosUntil is when the fault reverts itself (RFC 3339), empty if never.
	ChaosUntil = "envforge.chaos.until"
)

// IsNode reports whether a container with these labels is a node of an
// environment (and not, for example, a chaos helper).
func IsNode(l map[string]string) bool { return l[Node] != "" }

// ForEnv returns the labels for an environment-level resource (e.g. a network).
func ForEnv(env string) map[string]string {
	return map[string]string{Managed: "true", Env: env}
}

// ForNode returns the labels for a node's container.
func ForNode(env, node string) map[string]string {
	l := ForEnv(env)
	l[Node] = node
	return l
}

// EnvFilter returns a Docker filter matching all resources of an environment.
func EnvFilter(env string) client.Filters {
	return make(client.Filters).Add("label", Managed+"=true", Env+"="+env)
}

// ManagedFilter returns a Docker filter matching every resource created by envforge.
func ManagedFilter() client.Filters {
	return make(client.Filters).Add("label", Managed+"=true")
}
