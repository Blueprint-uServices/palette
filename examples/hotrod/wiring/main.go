package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/examples/hotrod/wiring/specs"
)

func main() {
	name := "HotRod"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Default,
	)
}
