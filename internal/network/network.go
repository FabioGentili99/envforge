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
func Remove(ctx context.Context, d host.Docker, env string) (removed bool, err error) {
	id, err := find(ctx, d, env)
	if err != nil || id == "" {
		return false, err
	}
	if _, err := d.NetworkRemove(ctx, id, client.NetworkRemoveOptions{}); err != nil {
		return false, fmt.Errorf("remove network %s: %w", Name(env), err)
	}
	return true, nil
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
