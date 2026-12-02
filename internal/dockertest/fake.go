// Package dockertest provides an in-memory fake of the Docker Engine API
// subset used by envforge (host.Docker), for unit tests.
package dockertest

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	dnetwork "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/host"
)

// Fake is an in-memory Docker daemon. It is safe for concurrent use.
// Read its exported state only once the code under test has returned.
type Fake struct {
	mu sync.Mutex

	Networks   []dnetwork.Summary
	Containers []container.Summary
	Volumes    map[string]map[string]string             // name -> labels
	Images     []image.Summary                          // listed by ImageList
	Created    map[string]client.ContainerCreateOptions // by container name
	Attached   map[string][]string                      // network ID -> containers added with NetworkConnect
	VolumeData map[string][]byte                        // volume name -> tar content (snapshots)
	Events     []string                                 // "start:<name>", "ready:<name>"

	// Behaviour knobs, keyed by container name.
	FailStart  map[string]bool
	ExitCode   map[string]int                      // container exits right after start
	Health     map[string][]container.HealthStatus // successive statuses; the last one repeats
	Logs       map[string]string                   // stdout content
	APIVersion string                              // reported by Ping (default "1.44")
}

var _ host.Docker = (*Fake)(nil)

// New returns an empty fake daemon.
func New() *Fake {
	return &Fake{
		Volumes:    map[string]map[string]string{},
		Created:    map[string]client.ContainerCreateOptions{},
		Attached:   map[string][]string{},
		VolumeData: map[string][]byte{},
		FailStart:  map[string]bool{},
		ExitCode:   map[string]int{},
		Health:     map[string][]container.HealthStatus{},
		Logs:       map[string]string{},
	}
}

// Ping implements host.Docker.
func (f *Fake) Ping(context.Context, client.PingOptions) (client.PingResult, error) {
	v := f.APIVersion
	if v == "" {
		v = "1.44"
	}
	return client.PingResult{APIVersion: v, OSType: "linux"}, nil
}

// ImageInspect implements host.Docker.
func (f *Fake) ImageInspect(context.Context, string, ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	return client.ImageInspectResult{}, nil // every image is "already present"
}

// ImagePull implements host.Docker.
func (f *Fake) ImagePull(context.Context, string, client.ImagePullOptions) (client.ImagePullResponse, error) {
	return nil, errors.New("dockertest: ImagePull not supported (ImageInspect always succeeds)")
}

// ImageList implements host.Docker.
func (f *Fake) ImageList(_ context.Context, o client.ImageListOptions) (client.ImageListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []image.Summary
	for _, img := range f.Images {
		if Matches(img.Labels, o.Filters) {
			out = append(out, img)
		}
	}
	return client.ImageListResult{Items: out}, nil
}

// ImageRemove implements host.Docker.
func (f *Fake) ImageRemove(_ context.Context, id string, _ client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Images = slices.DeleteFunc(f.Images, func(i image.Summary) bool { return i.ID == id })
	return client.ImageRemoveResult{}, nil
}

// NetworkCreate implements host.Docker.
func (f *Fake) NetworkCreate(_ context.Context, name string, o client.NetworkCreateOptions) (client.NetworkCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := dnetwork.Summary{}
	n.ID, n.Name, n.Labels = "net-"+name, name, o.Labels
	f.Networks = append(f.Networks, n)
	return client.NetworkCreateResult{ID: n.ID}, nil
}

// NetworkList implements host.Docker.
func (f *Fake) NetworkList(_ context.Context, o client.NetworkListOptions) (client.NetworkListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []dnetwork.Summary
	for _, n := range f.Networks {
		if Matches(n.Labels, o.Filters) {
			out = append(out, n)
		}
	}
	return client.NetworkListResult{Items: out}, nil
}

// NetworkRemove fails while extra containers are attached, like Docker does.
func (f *Fake) NetworkRemove(_ context.Context, id string, _ client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.Attached[id]) > 0 {
		return client.NetworkRemoveResult{}, fmt.Errorf("error while removing network: network %s has active endpoints %v", id, f.Attached[id])
	}
	f.Networks = slices.DeleteFunc(f.Networks, func(n dnetwork.Summary) bool { return n.ID == id })
	return client.NetworkRemoveResult{}, nil
}

// NetworkInspect reports the containers attached with NetworkConnect (keyed by name).
func (f *Fake) NetworkInspect(_ context.Context, id string, _ client.NetworkInspectOptions) (client.NetworkInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res := client.NetworkInspectResult{}
	res.Network.ID = id
	res.Network.Containers = map[string]dnetwork.EndpointResource{}
	for _, c := range f.Attached[id] {
		res.Network.Containers[c] = dnetwork.EndpointResource{Name: c}
	}
	return res, nil
}

// NetworkConnect implements host.Docker.
func (f *Fake) NetworkConnect(_ context.Context, id string, o client.NetworkConnectOptions) (client.NetworkConnectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Attached[id] = append(f.Attached[id], o.Container)
	f.Events = append(f.Events, "connect:"+o.Container+":"+id)
	return client.NetworkConnectResult{}, nil
}

// NetworkDisconnect implements host.Docker.
func (f *Fake) NetworkDisconnect(_ context.Context, id string, o client.NetworkDisconnectOptions) (client.NetworkDisconnectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Attached[id] = slices.DeleteFunc(f.Attached[id], func(c string) bool { return c == o.Container })
	return client.NetworkDisconnectResult{}, nil
}

// VolumeCreate implements host.Docker.
func (f *Fake) VolumeCreate(_ context.Context, o client.VolumeCreateOptions) (client.VolumeCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Volumes[o.Name] = o.Labels
	return client.VolumeCreateResult{}, nil
}

// VolumeList implements host.Docker.
func (f *Fake) VolumeList(_ context.Context, o client.VolumeListOptions) (client.VolumeListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var res client.VolumeListResult
	for name, l := range f.Volumes {
		if Matches(l, o.Filters) {
			res.Items = append(res.Items, volume.Volume{Name: name, Labels: l})
		}
	}
	return res, nil
}

// VolumeRemove implements host.Docker.
func (f *Fake) VolumeRemove(_ context.Context, name string, _ client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.Volumes, name)
	return client.VolumeRemoveResult{}, nil
}

// ContainerCreate implements host.Docker.
func (f *Fake) ContainerCreate(_ context.Context, o client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Created[o.Name] = o
	f.Containers = append(f.Containers, container.Summary{
		ID: o.Name, Names: []string{"/" + o.Name}, Image: o.Config.Image,
		Labels: o.Config.Labels, State: container.StateCreated,
	})
	return client.ContainerCreateResult{ID: o.Name}, nil
}

// ContainerStart implements host.Docker.
func (f *Fake) ContainerStart(_ context.Context, id string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailStart[id] {
		return client.ContainerStartResult{}, errors.New("boom")
	}
	f.Events = append(f.Events, "start:"+id)
	for i := range f.Containers {
		if f.Containers[i].ID == id {
			f.Containers[i].State = container.StateRunning
		}
	}
	return client.ContainerStartResult{}, nil
}

// ContainerInspect implements host.Docker.
func (f *Fake) ContainerInspect(_ context.Context, id string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := &container.State{Running: true}
	if code, ok := f.ExitCode[id]; ok {
		st = &container.State{ExitCode: code}
	} else if seq := f.Health[id]; len(seq) > 0 {
		st.Health = &container.Health{Status: seq[0]}
		if seq[0] == container.Unhealthy {
			st.Health.Log = []*container.HealthcheckResult{{ExitCode: 1, Output: "connection refused\n"}}
		}
		if len(seq) > 1 {
			f.Health[id] = seq[1:]
		}
	}
	if st.Running && (st.Health == nil || st.Health.Status == container.Healthy) {
		f.Events = append(f.Events, "ready:"+id)
	}
	return client.ContainerInspectResult{Container: container.InspectResponse{ID: id, State: st}}, nil
}

// ContainerList implements host.Docker.
func (f *Fake) ContainerList(_ context.Context, o client.ContainerListOptions) (client.ContainerListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []container.Summary
	for _, c := range f.Containers {
		if Matches(c.Labels, o.Filters) {
			out = append(out, c)
		}
	}
	return client.ContainerListResult{Items: out}, nil
}

// ContainerStop implements host.Docker.
func (f *Fake) ContainerStop(_ context.Context, id string, _ client.ContainerStopOptions) (client.ContainerStopResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Events = append(f.Events, "stop:"+id)
	for i := range f.Containers {
		if f.Containers[i].ID == id {
			f.Containers[i].State = container.StateExited
		}
	}
	return client.ContainerStopResult{}, nil
}

// ContainerRemove implements host.Docker.
func (f *Fake) ContainerRemove(_ context.Context, id string, _ client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Containers = slices.DeleteFunc(f.Containers, func(c container.Summary) bool { return c.ID == id })
	return client.ContainerRemoveResult{}, nil
}

// ContainerLogs implements host.Docker.
func (f *Fake) ContainerLogs(_ context.Context, id string, _ client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return io.NopCloser(bytes.NewReader(Multiplex(f.Logs[id]))), nil
}

// ContainerPause implements host.Docker.
func (f *Fake) ContainerPause(_ context.Context, id string, _ client.ContainerPauseOptions) (client.ContainerPauseResult, error) {
	f.SetState(id, container.StatePaused)
	f.mu.Lock()
	f.Events = append(f.Events, "pause:"+id)
	f.mu.Unlock()
	return client.ContainerPauseResult{}, nil
}

// ContainerUnpause implements host.Docker.
func (f *Fake) ContainerUnpause(_ context.Context, id string, _ client.ContainerUnpauseOptions) (client.ContainerUnpauseResult, error) {
	f.SetState(id, container.StateRunning)
	f.mu.Lock()
	f.Events = append(f.Events, "unpause:"+id)
	f.mu.Unlock()
	return client.ContainerUnpauseResult{}, nil
}

// mountedVolume returns the volume a created container mounts (the snapshot helpers mount one).
func (f *Fake) mountedVolume(id string) string {
	if o, ok := f.Created[id]; ok && o.HostConfig != nil {
		for _, m := range o.HostConfig.Mounts {
			if m.Type == "volume" {
				return m.Source
			}
		}
	}
	return ""
}

// CopyFromContainer returns the tar stored in VolumeData for the container's volume.
func (f *Fake) CopyFromContainer(_ context.Context, id string, _ client.CopyFromContainerOptions) (client.CopyFromContainerResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return client.CopyFromContainerResult{Content: io.NopCloser(bytes.NewReader(f.VolumeData[f.mountedVolume(id)]))}, nil
}

// CopyToContainer stores the tar into VolumeData for the container's volume.
func (f *Fake) CopyToContainer(_ context.Context, id string, o client.CopyToContainerOptions) (client.CopyToContainerResult, error) {
	data, err := io.ReadAll(o.Content)
	if err != nil {
		return client.CopyToContainerResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.VolumeData[f.mountedVolume(id)] = data
	return client.CopyToContainerResult{}, nil
}

// EventIndex returns the position of an event ("start:<name>"/"ready:<name>"), or -1.
func (f *Fake) EventIndex(e string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Index(f.Events, e)
}

// VolumeNames returns the sorted names of existing volumes.
func (f *Fake) VolumeNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.Volumes))
}

// SetState changes the state of a container (e.g. to simulate a crash).
func (f *Fake) SetState(id string, state container.ContainerState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.Containers {
		if f.Containers[i].ID == id {
			f.Containers[i].State = state
		}
	}
}

// Multiplex encodes s as a Docker stdout frame: 8-byte header + payload.
func Multiplex(s string) []byte {
	hdr := make([]byte, 8)
	hdr[0] = 1 // stdout
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(s)))
	return append(hdr, s...)
}

// Matches implements Docker's "label=key=value" filter semantics (all must match).
func Matches(l map[string]string, f client.Filters) bool {
	for kv := range f["label"] {
		k, v, hasValue := strings.Cut(kv, "=")
		got, present := l[k]
		if !present || (hasValue && got != v) { // "key" alone means: the label exists
			return false
		}
	}
	return true
}
