module github.com/blueprint-uservices/palette/plugins

go 1.20

require github.com/blueprint-uservices/blueprint/plugins v0.0.0-20240124230554-8949221e29cc

require (
	github.com/blueprint-uservices/palette/runtime v0.0.0
	golang.org/x/exp v0.0.0-20231110203233-9a3e6036ecaa
)

require (
	github.com/blueprint-uservices/blueprint/blueprint v0.0.0-20240120085724-a66c24cd32b1 // indirect
	github.com/otiai10/copy v1.11.0 // indirect
	golang.org/x/mod v0.14.0 // indirect
	golang.org/x/sys v0.14.0 // indirect
	golang.org/x/tools v0.15.0 // indirect
	gonum.org/v1/gonum v0.14.0 // indirect
)

replace github.com/blueprint-uservices/palette/runtime => ../runtime
