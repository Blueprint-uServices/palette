package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/examples/twoservice_simple/wiring/specs"
)

func main() {
	name := "twoservice"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Default,
		specs.Process,
		specs.Regen,
		specs.GCM,
	)
}
