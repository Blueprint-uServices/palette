// Package main provides an application for compiling wiring specs for the TrainTicket application.
//
// To display options and usage, invoke:
//
//	go run main.go -h
package main

import (
	"github.com/blueprint-uservices/blueprint/examples/trainticket/wiring/specs"
	"github.com/blueprint-uservices/blueprint/plugins/cmdbuilder"
)

func main() {
	name := "TrainTicket"
	cmdbuilder.MakeAndExecute(
		name,
		specs.Original,
		specs.Process,
		specs.Composite,
	)
}
