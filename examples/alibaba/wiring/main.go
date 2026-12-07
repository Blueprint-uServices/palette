package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/examples/alibaba/wiring/specs"
)

func main() {
	name := "alibaba"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Process,
		specs.Default,
		specs.Prune,
	)
}
