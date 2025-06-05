package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/twoservice/wiring/specs"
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
