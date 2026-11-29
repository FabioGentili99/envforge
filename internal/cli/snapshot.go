package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/FabioGentili99/envforge/internal/executor"
	"github.com/FabioGentili99/envforge/internal/snapshot"
	"github.com/FabioGentili99/envforge/internal/state"
)

func snapshotsDir() (string, error) {
	home, err := state.Home()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "snapshots"), nil
}

func newSnapshotCmd(opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Save and restore an environment's data (its named volumes)",
		Long: "A snapshot is a copy of an environment's named volumes (databases, Kafka logs...)\n" +
			"on every host, plus its spec, in ~/.envforge/snapshots/<env>/<name> (ADR-0043).\n\n" +
			"save works on a running environment: nodes are paused during the copy, which\n" +
			"gives a crash-consistent copy (like a power cut; databases recover from it).\n" +
			"For a clean copy, `envforge down` first: volumes survive down.\n" +
			"restore needs the environment to be down, then `envforge up` starts on the data.",
	}
	cmd.PersistentFlags().StringVar(&opts.env, "env", "", "environment name (default: name from the spec file)")
	cmd.AddCommand(newSnapshotSaveCmd(opts), newSnapshotRestoreCmd(opts), newSnapshotListCmd(opts), newSnapshotDeleteCmd(opts))
	return cmd
}

func newSnapshotSaveCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:     "save <name>",
		Short:   "Copy the environment's volumes into a new snapshot",
		Example: "  envforge snapshot save before-experiment -f examples/etl-pipeline/envforge.yaml",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := envName(opts)
			if err != nil {
				return err
			}
			dir, err := snapshotsDir()
			if err != nil {
				return err
			}
			var specPath string
			var specContent []byte
			if s, err := loadSpec(opts); err == nil && s.Name == env {
				specPath, _ = filepath.Abs(opts.file)
				specContent, _ = os.ReadFile(opts.file)
			}
			return withExecutor(cmd, envHosts(cmd, opts, env), func(ex *executor.Executor) error {
				m := &snapshot.Manager{Docker: ex.Docker, Remote: ex.Remote, Dir: dir, Out: cmd.OutOrStdout()}
				start := time.Now()
				snap, err := m.Save(cmd.Context(), env, args[0], specPath, specContent)
				if err != nil {
					return err
				}
				cmd.Printf("\n✓ snapshot %s of %s: %d volume(s), %s (%s)\n", snap.Name, env, len(snap.Volumes),
					snapshot.Human(snap.Size()), time.Since(start).Round(100*time.Millisecond))
				cmd.Printf("  restore: envforge down --env %s && envforge snapshot restore %s --env %s && envforge up\n", env, snap.Name, env)
				if len(snap.Paused) > 0 {
					cmd.Println("  tip: a snapshot taken after `envforge down` is consistent, smaller and much faster")
					cmd.Println("       (services shut down cleanly; e.g. Kafka trims its preallocated index files)")
				}
				recordSnapshot(cmd, env, "saved "+snap.Name)
				return nil
			})
		},
	}
}

func newSnapshotRestoreCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "restore <name>",
		Short: "Replace the environment's volumes with a snapshot (environment must be down)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := envName(opts)
			if err != nil {
				return err
			}
			dir, err := snapshotsDir()
			if err != nil {
				return err
			}
			snap, err := snapshot.Load(dir, env, args[0])
			if err != nil {
				return err
			}
			var remote []string // the hosts the snapshot's volumes live on
			for _, v := range snap.Volumes {
				if v.Host != "local" && !contains(remote, v.Host) {
					remote = append(remote, v.Host)
				}
			}
			sort.Strings(remote)
			return withExecutor(cmd, remote, func(ex *executor.Executor) error {
				m := &snapshot.Manager{Docker: ex.Docker, Remote: ex.Remote, Dir: dir, Out: cmd.OutOrStdout()}
				if _, err := m.Restore(cmd.Context(), env, args[0]); err != nil {
					return err
				}
				cmd.Printf("\n✓ %s restored to snapshot %s (taken %s); start it with envforge up\n", env, snap.Name, snap.Created.Local().Format("2006-01-02 15:04"))
				recordSnapshot(cmd, env, "restored "+snap.Name)
				return nil
			})
		},
	}
}

func newSnapshotListCmd(opts *options) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List snapshots",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			env := ""
			if !all {
				var err error
				if env, err = envName(opts); err != nil {
					return fmt.Errorf("%w (or pass --all)", err)
				}
			}
			dir, err := snapshotsDir()
			if err != nil {
				return err
			}
			list, err := snapshot.List(dir, env)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				cmd.Println("No snapshots.")
				return nil
			}
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(w, "ENV\tNAME\tCREATED\tVOLUMES\tSIZE\tCONSISTENCY")
			for _, s := range list {
				consistency := "clean (environment was down)"
				if len(s.Paused) > 0 {
					consistency = "crash-consistent (nodes paused)"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n", s.Env, s.Name, s.Created.Local().Format("2006-01-02 15:04"),
					len(s.Volumes), snapshot.Human(s.Size()), consistency)
			}
			return w.Flush()
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "snapshots of every environment")
	return cmd
}

func newSnapshotDeleteCmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a snapshot",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := envName(opts)
			if err != nil {
				return err
			}
			dir, err := snapshotsDir()
			if err != nil {
				return err
			}
			if err := snapshot.Delete(dir, env, args[0]); err != nil {
				return err
			}
			cmd.Printf("✓ deleted snapshot %s of %s\n", args[0], env)
			return nil
		},
	}
}

func recordSnapshot(cmd *cobra.Command, env, detail string) {
	if st := openState(cmd); st != nil {
		record(cmd, st, func(st *state.Store) error { return st.Snapshot(env, detail) })
		st.Close()
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
