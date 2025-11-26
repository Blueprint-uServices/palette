module workloadgen

go 1.22

toolchain go1.24.5

require (
	github.com/blueprint-uservices/blueprint/runtime v0.0.0-20250815220819-bcd4a51069cb
	workflow v0.0.0
)

require (
	github.com/blueprint-uservices/palette/runtime v0.0.0 // indirect
	golang.org/x/exp v0.0.0-20240416160154-fe59bbe5cc7f // indirect
	gonum.org/v1/gonum v0.15.1 // indirect
)

replace workflow => ../workflow

replace github.com/blueprint-uservices/palette/runtime => ../runtime

replace blueprint/goproc/wlgen_proc => ../wlgen_proc
