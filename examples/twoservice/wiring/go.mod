module github.com/blueprint-uservices/palette/twoservice/wiring

go 1.22.1

require (
	github.com/blueprint-uservices/blueprint/blueprint v0.0.0-20250528164249-772aced0559e
	github.com/blueprint-uservices/blueprint/plugins v0.0.0-20250528164249-772aced0559e
	github.com/blueprint-uservices/palette/twoservice/workflow v0.0.0
	github.com/blueprint-uservices/palette/twoservice/workloadgen v0.0.0
)

require (
	github.com/blueprint-uservices/blueprint/runtime v0.0.0-20250528164249-772aced0559e // indirect
	github.com/blueprint-uservices/palette/runtime v0.0.0 // indirect
	github.com/go-logr/logr v1.4.1 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/otiai10/copy v1.14.0 // indirect
	go.mongodb.org/mongo-driver v1.15.0 // indirect
	go.opentelemetry.io/otel v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/jaeger v1.17.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutmetric v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.26.0 // indirect
	go.opentelemetry.io/otel/metric v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.26.0 // indirect
	go.opentelemetry.io/otel/trace v1.26.0 // indirect
	golang.org/x/exp v0.0.0-20240416160154-fe59bbe5cc7f // indirect
	golang.org/x/mod v0.17.0 // indirect
	golang.org/x/sync v0.7.0 // indirect
	golang.org/x/sys v0.19.0 // indirect
	golang.org/x/tools v0.20.0 // indirect
	gonum.org/v1/gonum v0.15.1 // indirect
)

replace github.com/blueprint-uservices/palette/twoservice/workflow => ../workflow

replace github.com/blueprint-uservices/palette/twoservice/workloadgen => ../workloadgen

replace github.com/blueprint-uservices/palette/runtime => ../../../runtime
