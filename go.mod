module github.com/batorgil-it/qpay-go-otel

go 1.26.1

require (
	github.com/batorgil-it/qpay-go v1.0.0
	go.opentelemetry.io/otel v1.43.0
	go.opentelemetry.io/otel/trace v1.43.0
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/go-logr/logr v1.4.3 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel/metric v1.43.0 // indirect
	golang.org/x/net v0.43.0 // indirect
	golang.org/x/sync v0.20.0 // indirect
	resty.dev/v3 v3.0.0-beta.6 // indirect
)

replace github.com/batorgil-it/qpay-go => ../qpay-go
