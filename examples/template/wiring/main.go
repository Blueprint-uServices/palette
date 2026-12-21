package main

import (
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
	"github.com/blueprint-uservices/palette/examples/template/wiring/specs"
)

func main() {
	name := "template"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Process,
		specs.Composite,
	)
}
