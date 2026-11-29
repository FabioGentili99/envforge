package placement

import (
	"strings"
	"testing"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/spec"
)

func registry(names ...string) *host.Registry {
	r := &host.Registry{}
	for _, n := range names {
		_ = r.Add(host.Host{Name: n, SSH: []string{"pi@" + n + ".lan"}})
	}
	return r
}

func mustSpec(t *testing.T, yaml string) *spec.Spec {
	t.Helper()
	s, err := spec.Parse([]byte("apiVersion: envforge/v1\nname: etl\nnodes:\n" + yaml))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestValidPlacement(t *testing.T) {
	s := mustSpec(t, `
  - name: kafka
    image: apache/kafka:4.1.0
    ports: ["9092:9092"]
  - name: sensor
    image: sensor:1
    host: pi1
    dependsOn: [kafka]
    resources: { memory: 64Mi }
`)
	if err := Check(s, registry("pi1")); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if got := RemoteHosts(s); len(got) != 1 || got[0] != "pi1" {
		t.Errorf("RemoteHosts = %v", got)
	}
}

func TestPlacementProblems(t *testing.T) {
	s := mustSpec(t, `
  - name: warehouse
    image: postgres:17-alpine
    ports: ["15432:5432", "127.0.0.1:6000:6000"]
  - name: kafka
    image: apache/kafka:4.1.0
  - name: sensor
    image: sensor:1
    host: pi1
    dependsOn: [kafka, warehouse]
  - name: ghost
    image: x:1
    host: pi9
    resources: { memory: 32Mi }
`)
	err := Check(s, registry("pi1"))
	if err == nil {
		t.Fatal("want errors")
	}
	for _, want := range []string{
		`node ghost: host "pi9" is not registered (hosts: local, pi1)`,
		"node sensor: resources.memory is required on remote host pi1",
		`depends on kafka (host local), which other hosts reach as kafka:<port>: publish the ports`,
		`ports 15432:5432, 127.0.0.1:6000:6000 must be published with the same number on all interfaces (e.g. "5432:5432")`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("errors lack %q:\n%v", want, err)
		}
	}
}

// Nodes on the same host talk over their bridge network: no port rules apply.
func TestSameHostDependencyNeedsNoPorts(t *testing.T) {
	s := mustSpec(t, `
  - name: broker
    image: mosquitto:2
    host: pi1
    resources: { memory: 32Mi }
  - name: sensor
    image: sensor:1
    host: pi1
    dependsOn: [broker]
    resources: { memory: 32Mi }
`)
	if err := Check(s, registry("pi1")); err != nil {
		t.Errorf("same-host dependency: %v", err)
	}
}

func TestBudget(t *testing.T) {
	s := mustSpec(t, `
  - name: kafka
    image: apache/kafka:4.1.0
    resources: { memory: 1Gi }
  - name: a
    image: a:1
    host: pi1
    resources: { memory: 400Mi }
  - name: b
    image: b:1
    host: pi1
    resources: { memory: 300Mi }
`)
	capacity := map[string]int64{"pi1": 606 << 20} // 906Mi Pi 3B minus 300Mi reserve
	err := Budget(s, capacity)
	if err == nil || !strings.Contains(err.Error(), "host pi1: nodes a, b declare 700Mi of memory, but only 606Mi is available") {
		t.Fatalf("err = %v", err)
	}
	us := Usages(s, capacity)
	if len(us) != 2 || us[0].Host != "local" || us[1].Host != "pi1" || us[1].Fits() {
		t.Errorf("usages = %+v", us)
	}
	if err := Budget(s, map[string]int64{}); err != nil {
		t.Errorf("unknown capacity (host offline) must not fail the budget: %v", err)
	}
	s.Nodes[2].Resources.Memory = "200Mi"
	if err := Budget(s, capacity); err != nil {
		t.Errorf("600Mi fits in 606Mi: %v", err)
	}
}
