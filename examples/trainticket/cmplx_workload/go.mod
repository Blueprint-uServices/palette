module github.com/blueprint-uservices/blueprint/examples/trainticket/cmplx_workload

go 1.25.0

replace github.com/blueprint-uservices/blueprint/examples/trainticket/workflow => ../workflow

require github.com/blueprint-uservices/blueprint/examples/trainticket/workflow v0.0.0

require github.com/blueprint-uservices/blueprint/runtime v0.0.0-20240619221802-d064c5861c1e

require golang.org/x/exp v0.0.0-20240416160154-fe59bbe5cc7f
