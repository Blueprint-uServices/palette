package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/apollo/wiring/specs"
)

func main() {
	name := "apollo"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Default,
		specs.Process,
		specs.Concurrent,
		specs.Sequential,
		specs.GCM,
		specs.PFA,
		specs.Composite,
		specs.Downscale,
		specs.Recalibrate,
	)
}
