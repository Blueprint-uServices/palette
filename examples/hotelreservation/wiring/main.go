package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/examples/hotelreservation/wiring/specs"
)

func main() {
	name := "hr"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Process,
		specs.Composite,
		specs.Concurrent,
		specs.Sequential,
		specs.GCM,
		specs.PFA,
	)
}
