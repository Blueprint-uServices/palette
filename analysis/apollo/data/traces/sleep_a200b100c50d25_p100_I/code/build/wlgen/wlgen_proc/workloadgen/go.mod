module github.com/blueprint-uservices/palette/apollo/workloadgen

go 1.21.1

require github.com/blueprint-uservices/palette/apollo/workflow v0.0.0

require github.com/blueprint-uservices/blueprint/runtime v0.0.0-20250528164249-772aced0559e

require (
	golang.org/x/exp v0.0.0-20240416160154-fe59bbe5cc7f // indirect
	gonum.org/v1/gonum v0.15.1 // indirect
)

replace github.com/blueprint-uservices/palette/apollo/workflow => ../workflow

replace blueprint/goproc/wlgen_proc => ../wlgen_proc
