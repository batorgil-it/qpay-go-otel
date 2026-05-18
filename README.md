# qpay-go/opentelemetry

OpenTelemetry plugins for the [qpay-go](../qpay-go) SDK.

## Packages

| Package | Description |
| ------- | ----------- |
| `tracing` | Adds per-operation client spans to QPay V2 and QPay Quick clients |

## Installation

```bash
go get github.com/techpartners-asia/qpay-go/opentelemetry
```

## Usage

### QPay V2

```go
import (
    qpay "github.com/techpartners-asia/qpay-go/qpay_v2"
    "github.com/techpartners-asia/qpay-go/opentelemetry/tracing"
)

client := qpay.New(username, password, endpoint, callback, invoiceCode, merchantId)

if err := client.Use(tracing.NewPlugin()); err != nil {
    log.Fatal(err)
}

// Spans are created as root spans when called without a context.
resp, err := client.CreateInvoice(input)

// Pass a context to attach spans to an existing trace.
resp, err = client.WithContext(ctx).CreateInvoice(input)
```

### QPay Quick

```go
import (
    quick "github.com/techpartners-asia/qpay-go/qpay_quick"
    "github.com/techpartners-asia/qpay-go/opentelemetry/tracing"
)

client := quick.New(username, password, endpoint, callback, terminalID)

if err := client.Use(tracing.NewQuickPlugin()); err != nil {
    log.Fatal(err)
}

resp, err := client.WithContext(ctx).CreateInvoice(input)
```

### Custom TracerProvider

```go
client.Use(tracing.NewPlugin(tracing.WithTracerProvider(myProvider)))
```

## How it works

Each plugin registers a **before** and **after** hook around every default HTTP callback:

```
Before hook  →  [qpay default HTTP call]  →  After hook
   start span                                  end span
```

- The **before** hook starts a `SpanKindClient` span using `Statement.Context` as the parent. When `WithContext(ctx)` is used, the span becomes a child of the caller's active trace.
- The **after** hook ends the span, recording any error with `codes.Error`.

Each span carries these attributes:

| Attribute | Value |
| --------- | ----- |
| `rpc.service` | `qpay` |
| `http.method` | e.g. `POST`, `GET`, `DELETE` |
| `url.path` | e.g. `/invoice`, `/payment/check` |

## Span propagation

`WithContext` works the same way as GORM's `db.WithContext(ctx)`:

```go
// Without context — root spans, no parent trace
client.CreateInvoice(input)

// With context — child spans under the caller's active trace
client.WithContext(ctx).CreateInvoice(input)
```
