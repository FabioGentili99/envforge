package executor

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/FabioGentili99/envforge/internal/build"
	"github.com/FabioGentili99/envforge/internal/dockertest"
	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
)

const edgeSpec = `
apiVersion: envforge/v1
name: edge
nodes:
  - name: kafka
    image: apache/kafka:4.1.0
    ports: ["9092:9092"]
  - name: sensor
    image: sensor:1
    host: pi1
    dependsOn: [kafka]
    resources: { memory: 64Mi }
    volumes: ["readings:/data"]
`

func multiHostExecutor() (*Executor, *dockertest.Fake, *dockertest.Fake) {
	local, pi := dockertest.New(), dockertest.New()
	ex := newExecutor(local)
	ex.Remote = map[string]host.Docker{"pi1": pi}
	ex.Addresses = map[string]string{"local": "192.168.1.10", "pi1": "192.168.1.60"}
	return ex, local, pi
}

func TestUpPlacesNodesOnTheirHosts(t *testing.T) {
	ex, local, pi := multiHostExecutor()
	if err := ex.Up(context.Background(), mustParse(t, edgeSpec)); err != nil {
		t.Fatal(err)
	}
	kafka, onLocal := local.Created["edge-kafka"]
	sensor, onPi := pi.Created["edge-sensor"]
	if !onLocal || !onPi {
		t.Fatalf("kafka on local: %v, sensor on pi1: %v", onLocal, onPi)
	}
	if _, wrong := local.Created["edge-sensor"]; wrong {
		t.Error("sensor must not be created on the local host")
	}

	// Port-routed names: each node resolves the other one to its host's address.
	if !slices.Equal(sensor.HostConfig.ExtraHosts, []string{"kafka:192.168.1.10"}) {
		t.Errorf("sensor extra hosts = %v", sensor.HostConfig.ExtraHosts)
	}
	if !slices.Equal(kafka.HostConfig.ExtraHosts, []string{"sensor:192.168.1.60"}) {
		t.Errorf("kafka extra hosts = %v", kafka.HostConfig.ExtraHosts)
	}
	for _, want := range []string{"ENVFORGE_HOST=pi1", "ENVFORGE_HOST_IP=192.168.1.60", "ENVFORGE_NODE_NAME=sensor"} {
		if !slices.Contains(sensor.Config.Env, want) {
			t.Errorf("sensor env %v lacks %s", sensor.Config.Env, want)
		}
	}
	if sensor.Config.Labels[labels.Host] != "pi1" || kafka.Config.Labels[labels.Host] != "local" {
		t.Errorf("host labels: sensor %q, kafka %q", sensor.Config.Labels[labels.Host], kafka.Config.Labels[labels.Host])
	}
	// One bridge network per host; the volume lives where its node runs.
	if len(local.Networks) != 1 || len(pi.Networks) != 1 {
		t.Errorf("networks: local %d, pi1 %d; want one each", len(local.Networks), len(pi.Networks))
	}
	if _, ok := pi.Volumes["edge-readings"]; !ok || len(local.Volumes) != 0 {
		t.Errorf("volumes: pi1 %v, local %v", pi.VolumeNames(), local.VolumeNames())
	}
	// The dependency spans hosts: kafka starts first.
	if local.EventIndex("ready:edge-kafka") < 0 || pi.EventIndex("start:edge-sensor") < 0 {
		t.Errorf("events: local %v, pi1 %v", local.Events, pi.Events)
	}

	st, err := ex.Status(context.Background(), "edge")
	if err != nil || len(st) != 2 {
		t.Fatalf("status = %v, %v", st, err)
	}
	for _, n := range st {
		if (n.Node == "sensor") != (n.Host == "pi1") {
			t.Errorf("status host of %s = %s", n.Node, n.Host)
		}
	}

	// Down works from labels on every host, with a fresh executor (no memory of the up).
	ex2 := newExecutor(local)
	ex2.Remote = map[string]host.Docker{"pi1": pi}
	if err := ex2.Down(context.Background(), "edge", DownOptions{RemoveVolumes: true}); err != nil {
		t.Fatal(err)
	}
	if len(local.Containers)+len(pi.Containers)+len(local.Networks)+len(pi.Networks)+len(pi.Volumes) != 0 {
		t.Errorf("left behind: local %v/%v, pi1 %v/%v/%v", local.Containers, local.Networks, pi.Containers, pi.Networks, pi.VolumeNames())
	}
	if pi.EventIndex("stop:edge-sensor") < 0 {
		t.Error("the remote node must be stopped through its own daemon")
	}
}

func TestMultiHostNeedsAddressesAndClients(t *testing.T) {
	ex, _, _ := multiHostExecutor()
	delete(ex.Addresses, "local")
	err := ex.Up(context.Background(), mustParse(t, edgeSpec))
	if err == nil || !strings.Contains(err.Error(), "needs the address of host local") {
		t.Errorf("err = %v", err)
	}

	ex2 := newExecutor(dockertest.New()) // no client for pi1
	err = ex2.Up(context.Background(), mustParse(t, edgeSpec))
	if err == nil || !strings.Contains(err.Error(), "not connected to host pi1") {
		t.Errorf("err = %v", err)
	}
}

// Images of nodes on a remote host are built on that host (ADR-0040).
func TestRemoteBuildsRunOnTheirHost(t *testing.T) {
	s := mustParse(t, strings.Replace(edgeSpec, "    image: sensor:1\n", "    build: { git: https://github.com/x/sensor }\n", 1))

	ex, local, _ := multiHostExecutor()
	err := ex.Up(context.Background(), s)
	if err == nil || !strings.Contains(err.Error(), "no builder for host pi1") || len(local.Created) != 0 {
		t.Fatalf("without a builder for pi1: err = %v, created = %d", err, len(local.Created))
	}

	ex, _, pi := multiHostExecutor()
	localBuilder, piBuilder := &fakeBuilder{}, &fakeBuilder{}
	ex.Builder = localBuilder
	ex.HostBuilders = map[string]build.Builder{"pi1": piBuilder}
	if err := ex.Up(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if len(piBuilder.requests) != 1 || piBuilder.requests[0].Tag != "envforge/edge-sensor:latest" || len(localBuilder.requests) != 0 {
		t.Errorf("pi1 builds: %v, local builds: %v", piBuilder.requests, localBuilder.requests)
	}
	if img := pi.Created["edge-sensor"].Config.Image; img != "envforge/edge-sensor:latest" {
		t.Errorf("sensor runs %s, want the image built on pi1", img)
	}
}
