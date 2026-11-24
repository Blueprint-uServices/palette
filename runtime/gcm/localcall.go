package gcm

import (
	"context"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// LocalCall runs a call that downscaling made local inside the client and server
// spans it had before the merge, spending a gap from the overhead table around the
// server span. Returns the gap (µs) for the caller's model.
func LocalCall(ctx context.Context, iface, api string, overheads map[string][]float64, wait func(float64), call func(context.Context) error) (float64, error) {
	gap := SampleOverhead(overheads, api)
	tp := trace.SpanFromContext(ctx).TracerProvider()
	ctx, client := tp.Tracer(iface+"_OTServerWrapperInterface").
		Start(ctx, iface+"Client_"+api, trace.WithSpanKind(trace.SpanKindClient))
	wait(gap / 2)
	ctx, server := tp.Tracer(iface+"_GCMServerWrapperInterface").
		Start(ctx, iface+"_GCMServerWrapperInterfaceServer_"+api, trace.WithSpanKind(trace.SpanKindServer))

	err := call(ctx)
	if err != nil {
		server.SetStatus(codes.Error, err.Error())
		server.RecordError(err)
		client.RecordError(err)
	}
	server.End()
	wait(gap / 2)
	client.End()
	return gap, err
}

// LocalSpan runs a call that was local in the original system inside its server span.
func LocalSpan(ctx context.Context, iface, api string, call func(context.Context) error) error {
	ctx, server := trace.SpanFromContext(ctx).TracerProvider().Tracer(iface+"_GCMServerWrapperInterface").
		Start(ctx, iface+"_GCMServerWrapperInterfaceServer_"+api, trace.WithSpanKind(trace.SpanKindServer))
	err := call(ctx)
	if err != nil {
		server.SetStatus(codes.Error, err.Error())
		server.RecordError(err)
	}
	server.End()
	return err
}
