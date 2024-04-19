package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/examples/threeservice/wiring/specs"
)

func main() {
	name := "ThreeServices"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Default,
	)
}
