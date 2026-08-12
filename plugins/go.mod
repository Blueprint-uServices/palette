module github.com/blueprint-uservices/palette/plugins

go 1.25.0

require github.com/blueprint-uservices/blueprint/plugins v0.0.0-20260810164039-83c6feca6c74

require (
	github.com/blueprint-uservices/blueprint/blueprint v0.0.0-20260810164039-83c6feca6c74
	github.com/blueprint-uservices/palette/runtime v0.0.0
	github.com/stretchr/testify v1.11.1
	golang.org/x/exp v0.0.0-20260810151157-a8b543ca52da
)

require (
	github.com/blueprint-uservices/blueprint/runtime v0.0.0-20260810164039-83c6feca6c74 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/go-logr/logr v1.4.1 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/otiai10/copy v1.14.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	go.mongodb.org/mongo-driver v1.15.0 // indirect
	go.opentelemetry.io/otel v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutmetric v1.26.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.26.0 // indirect
	go.opentelemetry.io/otel/metric v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk v1.26.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.26.0 // indirect
	go.opentelemetry.io/otel/trace v1.26.0 // indirect
	golang.org/x/mod v0.38.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/tools v0.48.0 // indirect
	gonum.org/v1/gonum v0.15.1 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/blueprint-uservices/palette/runtime => ../runtime
