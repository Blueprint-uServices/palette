module github.com/blueprint-uservices/palette/examples/twoservice_simple/wiring

go 1.25.0

require (
	github.com/blueprint-uservices/blueprint/blueprint v0.0.0-20260810164039-83c6feca6c74
	github.com/blueprint-uservices/blueprint/plugins v0.0.0-20260621220031-8ce9074a5ddc
	github.com/blueprint-uservices/palette/examples/twoservice_simple/workflow v0.0.0
	github.com/blueprint-uservices/palette/examples/twoservice_simple/workloadgen v0.0.0
	github.com/blueprint-uservices/palette/plugins v0.0.0
)

require (
	github.com/blueprint-uservices/blueprint/runtime v0.0.0-20260810164039-83c6feca6c74 // indirect
	github.com/blueprint-uservices/palette/runtime v0.0.0 // indirect
	github.com/go-logr/logr v1.4.1 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/otiai10/copy v1.14.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/stretchr/objx v0.5.2 // indirect
	go.mongodb.org/mongo-driver v1.15.0 // indirect
	go.opentelemetry.io/otel v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/jaeger v1.17.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutmetric v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.26.0 // indirect
	go.opentelemetry.io/otel/metric v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.26.0 // indirect
	go.opentelemetry.io/otel/trace v1.26.0 // indirect
	golang.org/x/exp v0.0.0-20260611194520-c48552f49976 // indirect
	golang.org/x/mod v0.37.0 // indirect
	golang.org/x/sync v0.21.0 // indirect
	golang.org/x/sys v0.46.0 // indirect
	golang.org/x/tools v0.46.0 // indirect
	gonum.org/v1/gonum v0.17.0 // indirect
)

replace github.com/blueprint-uservices/palette/examples/twoservice_simple/workflow => ../workflow

replace github.com/blueprint-uservices/palette/examples/twoservice_simple/workloadgen => ../workloadgen

replace github.com/blueprint-uservices/palette/plugins => ../../../plugins

replace github.com/blueprint-uservices/palette/runtime => ../../../runtime
