package network_test

import (
	"context"
	"slices"
	"testing"

	"github.com/FabioGentili99/envforge/internal/dockertest"
	"github.com/FabioGentili99/envforge/internal/network"
)

func TestConnectIsIdempotentAndRemoveDisconnectsFirst(t *testing.T) {
	ctx := context.Background()
	f := dockertest.New()
	id, err := network.Ensure(ctx, f, "etl")
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		ok, err := network.Connect(ctx, f, "etl", "platform-alloy")
		if err != nil || !ok {
			t.Fatalf("Connect = %v, %v", ok, err)
		}
	}
	if got := f.Attached[id]; !slices.Equal(got, []string{"platform-alloy"}) {
		t.Fatalf("attached = %v, want the scraper once", got)
	}

	// Docker refuses to remove a network with active endpoints: Remove must disconnect them.
	removed, err := network.Remove(ctx, f, "etl")
	if err != nil || !removed {
		t.Fatalf("Remove = %v, %v", removed, err)
	}
	if len(f.Networks) != 0 {
		t.Error("network not removed")
	}
}

func TestConnectWithoutNetwork(t *testing.T) {
	ok, err := network.Connect(context.Background(), dockertest.New(), "nope", "platform-alloy")
	if ok || err != nil {
		t.Errorf("Connect = %v, %v; want false, nil", ok, err)
	}
}

func TestEnvs(t *testing.T) {
	ctx := context.Background()
	f := dockertest.New()
	for _, env := range []string{"etl", "platform"} {
		if _, err := network.Ensure(ctx, f, env); err != nil {
			t.Fatal(err)
		}
	}
	envs, err := network.Envs(ctx, f)
	slices.Sort(envs)
	if err != nil || !slices.Equal(envs, []string{"etl", "platform"}) {
		t.Errorf("Envs = %v, %v", envs, err)
	}
}
