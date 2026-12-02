package host

import (
	"context"
	"fmt"

	"github.com/moby/moby/client"
)

// Facts describe a Docker host, from `docker info`.
type Facts struct {
	ServerVersion string
	OS            string // e.g. "Debian GNU/Linux 12 (bookworm)"
	Kernel        string
	Arch          string // e.g. "aarch64", "x86_64"
	CPUs          int
	Memory        int64 // bytes
	CgroupVersion string
	CgroupDriver  string
	// NoMemoryLimit is set when the kernel can't enforce memory limits (the
	// memory cgroup is disabled, as on some Raspberry Pi OS kernels).
	NoMemoryLimit bool
}

// Infoer is the part of the Docker client that reports host facts.
type Infoer interface {
	Info(ctx context.Context, options client.InfoOptions) (client.SystemInfoResult, error)
}

// GetFacts asks the daemon about its host.
func GetFacts(ctx context.Context, d Infoer) (Facts, error) {
	res, err := d.Info(ctx, client.InfoOptions{})
	if err != nil {
		return Facts{}, fmt.Errorf("docker info: %w", err)
	}
	i := res.Info
	return Facts{
		ServerVersion: i.ServerVersion, OS: i.OperatingSystem, Kernel: i.KernelVersion, Arch: i.Architecture,
		CPUs: i.NCPU, Memory: i.MemTotal, CgroupVersion: i.CgroupVersion, CgroupDriver: string(i.CgroupDriver),
		NoMemoryLimit: !i.MemoryLimit,
	}, nil
}

// Platform returns the image platform of the host, e.g. "linux/arm64".
func (f Facts) Platform() string {
	switch f.Arch {
	case "x86_64", "amd64":
		return "linux/amd64"
	case "aarch64", "arm64":
		return "linux/arm64"
	case "armv7l", "armhf":
		return "linux/arm/v7"
	}
	return "linux/" + f.Arch
}

// Warnings lists what limits envforge on this host.
func (f Facts) Warnings() []string {
	var w []string
	if f.Platform() == "linux/arm/v7" {
		w = append(w, "32-bit ARM: envforge needs a 64-bit OS on Raspberry Pis (ADR-0016)")
	}
	if f.NoMemoryLimit {
		w = append(w, "memory limits are not enforced (memory cgroup disabled): on Raspberry Pi OS add "+
			"`cgroup_enable=memory cgroup_memory=1` to /boot/firmware/cmdline.txt and reboot")
	}
	if f.CgroupVersion == "2" {
		w = append(w, "cgroup v2: `chaos stress` needs --neighbor on this host (ADR-0035)")
	}
	if f.Memory > 0 && f.Memory < 2<<30 {
		w = append(w, "less than 2 GiB of memory: keep heavy services (Kafka, JVMs) on the local host (ADR-0016)")
	}
	return w
}
