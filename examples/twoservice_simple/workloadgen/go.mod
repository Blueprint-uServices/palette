module github.com/blueprint-uservices/palette/examples/twoservice_simple/workloadgen

go 1.22.1

require github.com/blueprint-uservices/palette/examples/twoservice_simple/workflow v0.0.0

require github.com/blueprint-uservices/blueprint/runtime v0.0.0-20250528164249-772aced0559e

require (
	golang.org/x/exp v0.0.0-20240416160154-fe59bbe5cc7f // indirect
	gonum.org/v1/gonum v0.15.1 // indirect
)

replace github.com/blueprint-uservices/palette/examples/twoservice_simple/workflow => ../workflow
