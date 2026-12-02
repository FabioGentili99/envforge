package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/host"
	"github.com/FabioGentili99/envforge/internal/ui"
)

func newUICmd() *cobra.Command {
	var (
		port int
		open bool
	)
	cmd := &cobra.Command{
		Use:   "ui",
		Short: "Open the web UI: environments, topology, live status and logs",
		Long: "Serve the web UI on http://localhost:<port> (localhost only) until Ctrl+C (ADR-0044).\n" +
			"It shows every environment, an interactive topology (nodes grouped by host, with\n" +
			"dependencies, state and active chaos faults), live logs, alerts, snapshots, history\n" +
			"and links to Grafana. It is read-only: changes go through the CLI.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := openStateStrict()
			if err != nil {
				return err
			}
			defer st.Close()
			dir, err := snapshotsDir()
			if err != nil {
				return err
			}
			return withDocker(cmd.Context(), func(d host.Docker) error {
				var conns []*host.Connection
				defer func() {
					for _, c := range conns {
						c.Close()
					}
				}()
				srv := &ui.Server{
					Docker: d, State: st, SnapshotsDir: dir,
					Connect: func(ctx context.Context, hosts []string) (map[string]host.Docker, error) {
						cs, _, err := connectHosts(ctx, hosts)
						out := map[string]host.Docker{}
						for name, c := range cs {
							conns = append(conns, c)
							out[name] = c
						}
						return out, err
					},
				}
				ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
				if err != nil {
					return fmt.Errorf("listen on port %d: %w (try --port)", port, err)
				}
				url := fmt.Sprintf("http://localhost:%d", ln.Addr().(*net.TCPAddr).Port)
				cmd.Printf("envforge UI on %s (Ctrl+C to stop)\n", url)
				if open {
					openBrowser(url)
				}
				// Requests share the command's context: Ctrl+C also ends the live streams.
				hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second,
					BaseContext: func(net.Listener) context.Context { return cmd.Context() }}
				go func() {
					<-cmd.Context().Done()
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					_ = hs.Shutdown(ctx)
				}()
				if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
					return err
				}
				return nil
			})
		},
	}
	cmd.Flags().IntVar(&port, "port", 4173, "port to listen on (localhost only)")
	cmd.Flags().BoolVar(&open, "open", false, "open the UI in the default browser")
	return cmd
}

func openBrowser(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start()
}
