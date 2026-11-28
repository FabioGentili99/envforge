package spec

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// PortMapping is a parsed entry of Node.Ports.
type PortMapping struct {
	HostIP        string // empty means all interfaces
	HostPort      uint16
	ContainerPort uint16
	Protocol      string // "tcp" or "udp"
}

// String formats the mapping in its canonical long form.
func (p PortMapping) String() string {
	s := fmt.Sprintf("%d:%d/%s", p.HostPort, p.ContainerPort, p.Protocol)
	if p.HostIP != "" {
		s = p.HostIP + ":" + s
	}
	return s
}

// ParsePort parses "8080", "8080:80", "127.0.0.1:8080:80", each optionally
// followed by "/tcp" or "/udp". A single number publishes the same port on the host.
func ParsePort(s string) (PortMapping, error) {
	p := PortMapping{Protocol: "tcp"}
	body, proto, hasProto := strings.Cut(strings.TrimSpace(s), "/")
	if hasProto {
		if proto != "tcp" && proto != "udp" {
			return p, fmt.Errorf("port %q: protocol must be tcp or udp", s)
		}
		p.Protocol = proto
	}

	parts := strings.Split(body, ":")
	var host, ctr string
	switch len(parts) {
	case 1:
		host, ctr = parts[0], parts[0]
	case 2:
		host, ctr = parts[0], parts[1]
	case 3:
		if _, err := netip.ParseAddr(parts[0]); err != nil {
			return p, fmt.Errorf("port %q: invalid host IP %q", s, parts[0])
		}
		p.HostIP, host, ctr = parts[0], parts[1], parts[2]
	default:
		return p, fmt.Errorf("port %q: expected [hostIP:]hostPort:containerPort", s)
	}

	var err error
	if p.HostPort, err = portNumber(host); err != nil {
		return p, fmt.Errorf("port %q: host port: %w", s, err)
	}
	if p.ContainerPort, err = portNumber(ctr); err != nil {
		return p, fmt.Errorf("port %q: container port: %w", s, err)
	}
	return p, nil
}

func portNumber(s string) (uint16, error) {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("%q is not a port number (1-65535)", s)
	}
	return uint16(n), nil
}
