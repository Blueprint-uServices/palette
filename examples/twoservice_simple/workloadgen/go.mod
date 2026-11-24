module github.com/blueprint-uservices/palette/examples/twoservice_simple/workloadgen

go 1.25.0

require github.com/blueprint-uservices/palette/examples/twoservice_simple/workflow v0.0.0

require github.com/blueprint-uservices/blueprint/runtime v0.0.0-20260810164039-83c6feca6c74

require (
	golang.org/x/exp v0.0.0-20260611194520-c48552f49976 // indirect
	gonum.org/v1/gonum v0.17.0 // indirect
)

replace github.com/blueprint-uservices/palette/examples/twoservice_simple/workflow => ../workflow
