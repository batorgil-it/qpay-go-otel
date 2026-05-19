// Package tracing provides OpenTelemetry tracing plugins for qpay-go clients.
//
// Both QPay V2 and QPay Quick are supported. Each plugin starts a client span
// immediately before the underlying HTTP call and ends it (recording any error)
// immediately after, giving you per-operation traces in your existing OTel pipeline.
//
// Usage — QPay V2:
//
//	import "github.com/batorgil-it/qpay-go/opentelemetry/tracing"
//
//	client := qpay_v2.New(username, password, endpoint, callback, invoiceCode, merchantId)
//	if err := client.Use(tracing.NewPlugin()); err != nil {
//	    log.Fatal(err)
//	}
//
// Usage — QPay Quick:
//
//	client := qpay_quick.New(username, password, endpoint, callback, invoiceCode, merchantId)
//	if err := client.Use(tracing.NewQuickPlugin()); err != nil {
//	    log.Fatal(err)
//	}
//
// To use a custom TracerProvider (e.g. from an SDK setup):
//
//	client.Use(tracing.NewPlugin(tracing.WithTracerProvider(myProvider)))
package tracing

import (
	quick "github.com/batorgil-it/qpay-go/qpay_quick"
	v2 "github.com/batorgil-it/qpay-go/qpay_v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	instrumentationName = "github.com/batorgil-it/qpay-go/opentelemetry/tracing"
	spanKey             = "otel:span"      // operation-level span
	httpSpanKey         = "otel:http:span" // http_request-level span (child of operation)
)

// Option configures the tracing plugin.
type Option func(*config)

type config struct {
	tracerProvider trace.TracerProvider
}

// WithTracerProvider sets a custom TracerProvider.
// Defaults to otel.GetTracerProvider() when not set.
func WithTracerProvider(tp trace.TracerProvider) Option {
	return func(c *config) {
		c.tracerProvider = tp
	}
}

func newTracer(opts []Option) trace.Tracer {
	cfg := &config{}
	for _, opt := range opts {
		opt(cfg)
	}
	tp := cfg.tracerProvider
	if tp == nil {
		tp = otel.GetTracerProvider()
	}
	return tp.Tracer(instrumentationName)
}

// ── QPay V2 ───────────────────────────────────────────────────────────────────

// V2Plugin adds OpenTelemetry tracing to a QPay V2 client.
// Register it via client.Use(tracing.NewPlugin()).
type V2Plugin struct {
	tracer trace.Tracer
}

// NewPlugin returns a V2Plugin that satisfies qpay_v2.Plugin.
func NewPlugin(opts ...Option) *V2Plugin {
	return &V2Plugin{tracer: newTracer(opts)}
}

// Name is the unique plugin identifier.
func (p *V2Plugin) Name() string { return "otel:tracing" }

// Initialize wires a before/after span pair into every operation processor.
func (p *V2Plugin) Initialize(h v2.Hooks) error {
	cb := h.Callback()

	type entry struct {
		proc *v2.Processor
		name string
	}
	ops := []entry{
		{cb.Auth(), "qpay:auth"},
		{cb.RefreshAuth(), "qpay:refresh_auth"},
		{cb.CreateInvoice(), "qpay:create_invoice"},
		{cb.CreateEbarimtInvoice(), "qpay:create_ebarimt_invoice"},
		{cb.GetInvoice(), "qpay:get_invoice"},
		{cb.CancelInvoice(), "qpay:cancel_invoice"},
		{cb.GetPayment(), "qpay:get_payment"},
		{cb.CheckPayment(), "qpay:check_payment"},
		{cb.CancelPayment(), "qpay:cancel_payment"},
		{cb.RefundPayment(), "qpay:refund_payment"},
		{cb.GetPaymentList(), "qpay:get_payment_list"},
		{cb.CreateEbarimt(), "qpay:create_ebarimt"},
		{cb.CancelEbarimt(), "qpay:cancel_ebarimt"},
	}

	for _, op := range ops {
		if err := registerV2Hooks(p.tracer, op.proc, op.name); err != nil {
			return err
		}
	}

	// http_request is nested inside each operation — use a separate key and
	// a fixed span name so it doesn't collide with the operation-level span.
	return registerV2HttpHooks(p.tracer, cb.HttpRequest())
}

func registerV2Hooks(tracer trace.Tracer, proc *v2.Processor, defaultName string) error {
	if err := proc.Before(defaultName).Register(
		"otel:"+defaultName+":before",
		func(ctx *v2.Context) {
			newCtx, span := tracer.Start(
				ctx.Statement.Context,
				ctx.Statement.Operation,
				trace.WithSpanKind(trace.SpanKindClient),
				trace.WithAttributes(
					attribute.String("rpc.service", "qpay"),
					attribute.String("http.method", ctx.Statement.API.Method),
					attribute.String("url.path", ctx.Statement.API.Url+ctx.Statement.URLExt),
				),
			)
			ctx.Statement.Settings.Store(spanKey, span)
			// Propagate so nested spans (http_request) become children.
			ctx.Statement.Context = newCtx
		},
	); err != nil {
		return err
	}

	return proc.After(defaultName).Register(
		"otel:"+defaultName+":after",
		func(ctx *v2.Context) {
			v, ok := ctx.Statement.Settings.Load(spanKey)
			if !ok {
				return
			}
			span := v.(trace.Span)
			if ctx.Error != nil {
				span.RecordError(ctx.Error)
				span.SetStatus(codes.Error, ctx.Error.Error())
			} else {
				span.SetStatus(codes.Ok, "")
			}
			span.End()
		},
	)
}

// registerV2HttpHooks wires a child span around the actual HTTP call.
// It uses httpSpanKey (not spanKey) to avoid colliding with the operation span.
func registerV2HttpHooks(tracer trace.Tracer, proc *v2.Processor) error {
	if err := proc.Before("qpay:http_request").Register(
		"otel:http_request:before",
		func(ctx *v2.Context) {
			// ctx.Statement.Context holds the operation span as active parent.
			newCtx, span := tracer.Start(
				ctx.Statement.Context,
				"http_request",
				trace.WithSpanKind(trace.SpanKindClient),
				trace.WithAttributes(
					attribute.String("rpc.service", "qpay"),
					attribute.String("http.method", ctx.Statement.API.Method),
					attribute.String("url.path", ctx.Statement.API.Url+ctx.Statement.URLExt),
				),
			)
			ctx.Statement.Settings.Store(httpSpanKey, span)
			// Propagate so auth/refresh spans become children of this span.
			ctx.Statement.Context = newCtx
		},
	); err != nil {
		return err
	}

	return proc.After("qpay:http_request").Register(
		"otel:http_request:after",
		func(ctx *v2.Context) {
			v, ok := ctx.Statement.Settings.Load(httpSpanKey)
			if !ok {
				return
			}
			span := v.(trace.Span)
			if ctx.Error != nil {
				span.RecordError(ctx.Error)
				span.SetStatus(codes.Error, ctx.Error.Error())
			} else {
				span.SetStatus(codes.Ok, "")
			}
			span.End()
		},
	)
}

// ── QPay Quick ────────────────────────────────────────────────────────────────

// QuickPlugin adds OpenTelemetry tracing to a QPay Quick client.
// Register it via client.Use(tracing.NewQuickPlugin()).
type QuickPlugin struct {
	tracer trace.Tracer
}

// NewQuickPlugin returns a QuickPlugin that satisfies qpay_quick.Plugin.
func NewQuickPlugin(opts ...Option) *QuickPlugin {
	return &QuickPlugin{tracer: newTracer(opts)}
}

// Name is the unique plugin identifier.
func (p *QuickPlugin) Name() string { return "otel:tracing" }

// Initialize wires a before/after span pair into every operation processor.
func (p *QuickPlugin) Initialize(h quick.Hooks) error {
	cb := h.Callback()

	type entry struct {
		proc *quick.Processor
		name string
	}
	ops := []entry{
		{cb.Auth(), "qpay:auth"},
		{cb.RefreshAuth(), "qpay:refresh_auth"},
		{cb.CreateCompany(), "qpay:create_company"},
		{cb.CreatePerson(), "qpay:create_person"},
		{cb.UpdateCompany(), "qpay:update_company"},
		{cb.UpdatePerson(), "qpay:update_person"},
		{cb.GetMerchant(), "qpay:get_merchant"},
		{cb.DeleteMerchant(), "qpay:delete_merchant"},
		{cb.ListMerchant(), "qpay:list_merchant"},
		{cb.GetAimagHot(), "qpay:get_aimag_hot"},
		{cb.GetSumDuureg(), "qpay:get_sum_duureg"},
		{cb.CreateInvoice(), "qpay:create_invoice"},
		{cb.GetInvoice(), "qpay:get_invoice"},
		{cb.CancelInvoice(), "qpay:cancel_invoice"},
		{cb.CheckPayment(), "qpay:check_payment"},
	}

	for _, op := range ops {
		if err := registerQuickHooks(p.tracer, op.proc, op.name); err != nil {
			return err
		}
	}

	return registerQuickHttpHooks(p.tracer, cb.HttpRequest())
}

func registerQuickHooks(tracer trace.Tracer, proc *quick.Processor, defaultName string) error {
	if err := proc.Before(defaultName).Register(
		"otel:"+defaultName+":before",
		func(ctx *quick.Context) {
			newCtx, span := tracer.Start(
				ctx.Statement.Context,
				ctx.Statement.Operation,
				trace.WithSpanKind(trace.SpanKindClient),
				trace.WithAttributes(
					attribute.String("rpc.service", "qpay"),
					attribute.String("http.method", ctx.Statement.API.Method),
					attribute.String("url.path", ctx.Statement.API.Url+ctx.Statement.URLExt),
				),
			)
			ctx.Statement.Settings.Store(spanKey, span)
			ctx.Statement.Context = newCtx
		},
	); err != nil {
		return err
	}

	return proc.After(defaultName).Register(
		"otel:"+defaultName+":after",
		func(ctx *quick.Context) {
			v, ok := ctx.Statement.Settings.Load(spanKey)
			if !ok {
				return
			}
			span := v.(trace.Span)
			if ctx.Error != nil {
				span.RecordError(ctx.Error)
				span.SetStatus(codes.Error, ctx.Error.Error())
			} else {
				span.SetStatus(codes.Ok, "")
			}
			span.End()
		},
	)
}

func registerQuickHttpHooks(tracer trace.Tracer, proc *quick.Processor) error {
	if err := proc.Before("qpay:http_request").Register(
		"otel:http_request:before",
		func(ctx *quick.Context) {
			newCtx, span := tracer.Start(
				ctx.Statement.Context,
				"http_request",
				trace.WithSpanKind(trace.SpanKindClient),
				trace.WithAttributes(
					attribute.String("rpc.service", "qpay"),
					attribute.String("http.method", ctx.Statement.API.Method),
					attribute.String("url.path", ctx.Statement.API.Url+ctx.Statement.URLExt),
				),
			)
			ctx.Statement.Settings.Store(httpSpanKey, span)
			ctx.Statement.Context = newCtx
		},
	); err != nil {
		return err
	}

	return proc.After("qpay:http_request").Register(
		"otel:http_request:after",
		func(ctx *quick.Context) {
			v, ok := ctx.Statement.Settings.Load(httpSpanKey)
			if !ok {
				return
			}
			span := v.(trace.Span)
			if ctx.Error != nil {
				span.RecordError(ctx.Error)
				span.SetStatus(codes.Error, ctx.Error.Error())
			} else {
				span.SetStatus(codes.Ok, "")
			}
			span.End()
		},
	)
}
