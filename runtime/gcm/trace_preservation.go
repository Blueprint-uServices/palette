package gcm

import (
	"context"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Trace preservation: a call that runs in the caller's process emits the spans
// Blueprint's wrappers would have emitted, so a downscaled system's traces keep the
// original system's shape.

// ClientSpan opens the span the OpenTelemetry client wrapper opens for a call to api.
// Use it, with ServerSpan inside, for a call that was between services in the original
// and that downscaling made local. end(err) records err, if any, and ends the span.
func ClientSpan(ctx context.Context, iface, api string) (spanCtx context.Context, end func(err error)) {
	spanCtx, span := trace.SpanFromContext(ctx).TracerProvider().Tracer(iface+"_OTServerWrapperInterface").
		Start(ctx, iface+"Client_"+api, trace.WithSpanKind(trace.SpanKindClient))
	return spanCtx, func(err error) {
		if err != nil {
			span.RecordError(err)
		}
		span.End()
	}
}

// ServerSpan opens the span the GCM server wrapper opens for api. Use it alone for a
// call that was already local in the original, or inside ClientSpan.
func ServerSpan(ctx context.Context, iface, api string) (spanCtx context.Context, end func(err error)) {
	spanCtx, span := trace.SpanFromContext(ctx).TracerProvider().Tracer(iface+"_GCMServerWrapperInterface").
		Start(ctx, iface+"_GCMServerWrapperInterfaceServer_"+api, trace.WithSpanKind(trace.SpanKindServer))
	return spanCtx, func(err error) {
		if err != nil {
			span.SetStatus(codes.Error, err.Error())
			span.RecordError(err)
		}
		span.End()
	}
}
