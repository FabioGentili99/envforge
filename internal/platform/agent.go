package platform

import (
	"fmt"
	"strings"

	envforge "github.com/FabioGentili99/envforge"
	"github.com/FabioGentili99/envforge/internal/spec"
)

// Host agents (ADR-0041): each remote host runs one Grafana Alloy, as an
// envforge environment named "agents-<host>", that collects container and
// host metrics, scrapes service metrics, ships logs, and pushes everything to
// the platform on the machine running envforge.

// AgentPrefix starts the environment name of a host's agent.
const AgentPrefix = "agents-"

// AgentImage is the agent's image (multi-arch, including arm64).
const AgentImage = "grafana/alloy:v1.10.0"

// AgentNode is the agent's node name.
const AgentNode = "alloy"

// AgentMemory is the agent's memory limit; the host's reserve (ADR-0016) covers it.
const AgentMemory = "160Mi"

// AgentEnv returns the environment name of a host's agent.
func AgentEnv(hostName string) string { return AgentPrefix + hostName }

// AgentContainer returns the container name of a host's agent.
func AgentContainer(hostName string) string { return AgentEnv(hostName) + "-" + AgentNode }

// AgentSpec returns the agent environment of a host. push is the address
// where that host reaches the platform's Prometheus (9090) and Loki (3100).
func AgentSpec(hostName, push string) (*spec.Spec, error) {
	tmpl, err := envforge.Platform.ReadFile("platform/agent/config.alloy")
	if err != nil {
		return nil, err
	}
	config := strings.NewReplacer("__HOST__", hostName, "__PUSH__", push).Replace(string(tmpl))
	s := &spec.Spec{
		APIVersion: spec.APIVersion,
		Name:       AgentEnv(hostName),
		Nodes: []spec.Node{{
			Name: AgentNode,
			Host: hostName,
			// The config travels in an environment variable and is written at start:
			// nothing has to be copied to the host.
			Image:      AgentImage,
			Entrypoint: []string{"/bin/sh", "-c"},
			Command: []string{`printf '%s' "$ENVFORGE_ALLOY_CONFIG" > /tmp/config.alloy && ` +
				`exec /bin/alloy run --server.http.listen-addr=0.0.0.0:12345 --storage.path=/var/lib/alloy/data /tmp/config.alloy`},
			Env: map[string]string{"ENVFORGE_ALLOY_CONFIG": config},
			Volumes: []string{
				"/:/rootfs:ro",
				"/var/run:/var/run:ro",
				"/sys:/sys:ro",
				"/var/lib/docker:/var/lib/docker:ro",
				"/proc:/host/proc:ro",
				"alloy-data:/var/lib/alloy/data", // read positions: no lost or repeated log lines
			},
			Resources: spec.Resources{CPUs: 0.5, Memory: AgentMemory},
		}},
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("agent spec: %w", err)
	}
	return s, nil
}

// IsAgentEnv reports whether an environment is a host agent.
func IsAgentEnv(env string) bool { return strings.HasPrefix(env, AgentPrefix) }
