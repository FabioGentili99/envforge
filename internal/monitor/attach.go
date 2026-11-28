package monitor

import (
	"context"
	"errors"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/network"
	"github.com/FabioGentili99/envforge/internal/platform"
)

// errScraperDown means the platform's scraper (Alloy) is not running.
var errScraperDown = errors.New("platform scraper is not running")

// Attach connects the platform's scraper to an environment's network, so it
// can reach the nodes' metrics endpoints (ADR-0031). It returns false, and no
// error, when the platform is not running: `envforge platform up` attaches to
// every running environment later.
func Attach(ctx context.Context, d host.Docker, env string) (bool, error) {
	if env == platform.Name {
		return false, nil // the scraper is a member of the platform network already
	}
	if err := scraperRunning(ctx, d); err != nil {
		if errors.Is(err, errScraperDown) {
			return false, nil
		}
		return false, err
	}
	return network.Connect(ctx, d, env, platform.ScraperContainer)
}

// AttachAll attaches the scraper to every environment that has a network and
// returns their names. Used by `envforge platform up`, since a new scraper
// container starts with no environment networks.
func AttachAll(ctx context.Context, d host.Docker) ([]string, error) {
	envs, err := network.Envs(ctx, d)
	if err != nil {
		return nil, err
	}
	var attached []string
	var errs []error
	for _, env := range envs {
		ok, err := Attach(ctx, d, env)
		switch {
		case err != nil:
			errs = append(errs, err)
		case ok:
			attached = append(attached, env)
		}
	}
	return attached, errors.Join(errs...)
}

func scraperRunning(ctx context.Context, d host.Docker) error {
	res, err := d.ContainerInspect(ctx, platform.ScraperContainer, client.ContainerInspectOptions{})
	if cerrdefs.IsNotFound(err) {
		return errScraperDown
	}
	if err != nil {
		return err
	}
	if st := res.Container.State; st == nil || !st.Running {
		return errScraperDown
	}
	return nil
}
