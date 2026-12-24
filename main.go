// Command vman runs the VM controller, runtime, diagnostics or dashboard preview.
package main

import (
	"embed"

	"vman/internal/manager"
)

//go:embed static
var files embed.FS

// Keep these linker symbols stable for existing installer and custom builds.
var defaultMachinesDir, buildVersion, buildRevision string

func main() {
	manager.Main(files, defaultMachinesDir, buildVersion, buildRevision)
}
