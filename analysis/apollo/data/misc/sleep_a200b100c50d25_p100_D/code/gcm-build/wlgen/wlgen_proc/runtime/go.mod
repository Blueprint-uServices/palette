module github.com/blueprint-uservices/palette/runtime

go 1.20

require gonum.org/v1/gonum v0.14.0

require golang.org/x/exp v0.0.0-20230321023759-10a507213a29 // indirect

replace workflow => ../workflow

replace workloadgen => ../workloadgen

replace blueprint/goproc/wlgen_proc => ../wlgen_proc
