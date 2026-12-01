package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/examples/uber/wiring/specs"
)

func main() {
	name := "uber"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Process,
		specs.Sanitize,
		specs.Default,
		specs.Entrypoints,
		specs.Prune,
		specs.Downscale,
		specs.Composite,
		specs.Recalibrate,
	)
}
