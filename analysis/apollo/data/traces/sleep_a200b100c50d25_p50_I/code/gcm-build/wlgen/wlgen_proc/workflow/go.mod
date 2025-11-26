module workflow

go 1.21

require github.com/blueprint-uservices/palette/runtime v0.0.0

replace github.com/blueprint-uservices/palette/runtime => ../runtime

replace workloadgen => ../workloadgen

replace blueprint/goproc/wlgen_proc => ../wlgen_proc
