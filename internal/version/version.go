// Package version exposes build information injected at link time.
package version

import (
	"fmt"
	"runtime"
)

// These variables are set with -ldflags "-X ..." by the Makefile and by GoReleaser.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// String returns a human-readable description of the build.
func String() string {
	return fmt.Sprintf("envforge %s (commit %s, built %s, %s/%s)",
		Version, Commit, Date, runtime.GOOS, runtime.GOARCH)
}
