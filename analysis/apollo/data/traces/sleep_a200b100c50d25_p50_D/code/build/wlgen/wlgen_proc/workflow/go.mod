module github.com/blueprint-uservices/palette/apollo/workflow

go 1.22.1

require gonum.org/v1/gonum v0.14.0 // indirect

replace github.com/blueprint-uservices/palette/apollo/workloadgen => ../workloadgen

replace blueprint/goproc/wlgen_proc => ../wlgen_proc
