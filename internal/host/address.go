package host

import (
	"context"
	"fmt"
	"net"
)

// ResolveIPv4 returns an IPv4 address for addr, an IP literal or a host name.
// Docker's extra_hosts entries need IP addresses, not names.
func ResolveIPv4(ctx context.Context, addr string) (string, error) {
	if ip := net.ParseIP(addr); ip != nil {
		if ip.To4() == nil {
			return "", fmt.Errorf("%s is an IPv6 address; port-routed networking uses IPv4", addr)
		}
		return ip.String(), nil
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", addr)
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s to an IPv4 address: %w", addr, err)
	}
	if len(ips) == 0 {
		return "", fmt.Errorf("cannot resolve %s to an IPv4 address: no IPv4 address found", addr)
	}
	return ips[0].String(), nil
}

// LocalIPTowards returns the IP of the local interface that routes to ip:
// the address a remote host uses to reach this machine. No packet is sent.
func LocalIPTowards(ip string) (string, error) {
	conn, err := net.Dial("udp4", net.JoinHostPort(ip, "9"))
	if err != nil {
		return "", fmt.Errorf("no route to %s: %w", ip, err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

// IsLoopback reports whether ip is a loopback address (127.x, ::1).
func IsLoopback(ip string) bool {
	parsed := net.ParseIP(ip)
	return parsed != nil && parsed.IsLoopback()
}
