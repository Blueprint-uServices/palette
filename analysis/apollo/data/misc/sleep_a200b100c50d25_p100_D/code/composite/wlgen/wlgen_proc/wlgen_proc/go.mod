module blueprint/goproc/wlgen_proc

go 1.25

require (
	github.com/blueprint-uservices/blueprint/runtime v0.0.0-20260621220031-8ce9074a5ddc
	github.com/blueprint-uservices/palette/runtime v0.0.0
	go.opentelemetry.io/otel/trace v1.26.0
	workflow v0.0.0
	workloadgen v0.0.0-00010101000000-000000000000
)

require (
	github.com/go-logr/logr v1.4.1 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	go.mongodb.org/mongo-driver v1.15.0 // indirect
	go.opentelemetry.io/otel v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/jaeger v1.17.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutmetric v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.26.0 // indirect
	go.opentelemetry.io/otel/metric v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.26.0 // indirect
	golang.org/x/exp v0.0.0-20240416160154-fe59bbe5cc7f // indirect
	golang.org/x/sys v0.19.0 // indirect
	gonum.org/v1/gonum v0.15.1 // indirect
)

replace github.com/blueprint-uservices/palette/runtime => ../runtime

replace workflow => ../workflow

replace workloadgen => ../workloadgen
