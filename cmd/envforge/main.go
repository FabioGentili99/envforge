// Command envforge builds, monitors and tears down multi-node test
// environments for distributed systems.
package main

import (
	"os"

	"github.com/FabioGentili99/envforge/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
