package network

import (
	"context"
	"fmt"

	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/labels"
)

// Name returns the Docker network name used by an environment.
func Name(env string) string { return "envforge-" + env }

// Ensure returns the ID of the environment's bridge network, creating it if needed.
// Containers attached to a user-defined bridge network resolve each other by
// name through Docker's embedded DNS server.
func Ensure(ctx context.Context, d host.Docker, env string) (string, error) {
	id, err := find(ctx, d, env)
	if err != nil || id != "" {
		return id, err
	}
	res, err := d.NetworkCreate(ctx, Name(env), client.NetworkCreateOptions{
		Driver: "bridge",
		Labels: labels.ForEnv(env),
	})
	if err != nil {
		return "", fmt.Errorf("create network %s: %w", Name(env), err)
	}
	return res.ID, nil
}

// Remove deletes the environment's network. It is a no-op if the network doesn't exist.
// Containers of other environments still attached (the platform's Alloy) are
// disconnected first: Docker refuses to remove a network with active endpoints.
func Remove(ctx context.Context, d host.Docker, env string) (removed bool, err error) {
	id, err := find(ctx, d, env)
	if err != nil || id == "" {
		return false, err
	}
	if res, err := d.NetworkInspect(ctx, id, client.NetworkInspectOptions{}); err == nil {
		for ctr := range res.Network.Containers {
			if _, err := d.NetworkDisconnect(ctx, id, client.NetworkDisconnectOptions{Container: ctr, Force: true}); err != nil {
				return false, fmt.Errorf("disconnect %s from network %s: %w", ctr, Name(env), err)
			}
		}
	}
	if _, err := d.NetworkRemove(ctx, id, client.NetworkRemoveOptions{}); err != nil {
		return false, fmt.Errorf("remove network %s: %w", Name(env), err)
	}
	return true, nil
}

// Connect attaches a container (by name) to the environment's network, so it
// can reach the nodes. It is a no-op if the container is already attached.
// Returns false if the environment has no network.
func Connect(ctx context.Context, d host.Docker, env, containerName string) (bool, error) {
	id, err := find(ctx, d, env)
	if err != nil || id == "" {
		return false, err
	}
	res, err := d.NetworkInspect(ctx, id, client.NetworkInspectOptions{})
	if err != nil {
		return false, fmt.Errorf("inspect network %s: %w", Name(env), err)
	}
	for _, ep := range res.Network.Containers {
		if ep.Name == containerName {
			return true, nil
		}
	}
	if _, err := d.NetworkConnect(ctx, id, client.NetworkConnectOptions{Container: containerName}); err != nil {
		return false, fmt.Errorf("connect %s to network %s: %w", containerName, Name(env), err)
	}
	return true, nil
}

// Envs returns the names of all environments that have a network.
func Envs(ctx context.Context, d host.Docker) ([]string, error) {
	res, err := d.NetworkList(ctx, client.NetworkListOptions{Filters: labels.ManagedFilter()})
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	var envs []string
	for _, n := range res.Items {
		if env := n.Labels[labels.Env]; env != "" && n.Name == Name(env) {
			envs = append(envs, env)
		}
	}
	return envs, nil
}

// find looks the network up by its envforge labels and exact name.
func find(ctx context.Context, d host.Docker, env string) (string, error) {
	res, err := d.NetworkList(ctx, client.NetworkListOptions{Filters: labels.EnvFilter(env)})
	if err != nil {
		return "", fmt.Errorf("list networks: %w", err)
	}
	for _, n := range res.Items {
		if n.Name == Name(env) {
			return n.ID, nil
		}
	}
	return "", nil
}
