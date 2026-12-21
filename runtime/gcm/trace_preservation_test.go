package gcm

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

const (
	clientName = "Service9InterfaceClient_Service9_Operation1"
	serverName = "Service9Interface_GCMServerWrapperInterfaceServer_Service9_Operation1"
)

// recorded starts a root span, runs f under it and returns the ended spans by name.
func recorded(t *testing.T, f func(ctx context.Context)) (map[string]sdktrace.ReadOnlySpan, trace.Span) {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	ctx, root := tp.Tracer("root").Start(context.Background(), "root")
	f(ctx)
	root.End()
	byName := map[string]sdktrace.ReadOnlySpan{}
	for _, s := range rec.Ended() {
		byName[s.Name()] = s
	}
	return byName, root
}

func TestClientServerSpans(t *testing.T) {
	spans, root := recorded(t, func(ctx context.Context) {
		ctx, endClient := ClientSpan(ctx, "Service9Interface", "Service9_Operation1")
		_, endServer := ServerSpan(ctx, "Service9Interface", "Service9_Operation1")
		endServer(nil)
		endClient(nil)
	})
	client, server := spans[clientName], spans[serverName]
	if client == nil || server == nil {
		t.Fatalf("missing span, got %v", spans)
	}
	if client.SpanKind() != trace.SpanKindClient || server.SpanKind() != trace.SpanKindServer {
		t.Errorf("kinds: client %v, server %v", client.SpanKind(), server.SpanKind())
	}
	if client.InstrumentationScope().Name != "Service9Interface_OTServerWrapperInterface" ||
		server.InstrumentationScope().Name != "Service9Interface_GCMServerWrapperInterface" {
		t.Errorf("tracer names: %q, %q", client.InstrumentationScope().Name, server.InstrumentationScope().Name)
	}
	if client.Parent().SpanID() != root.SpanContext().SpanID() || server.Parent().SpanID() != client.SpanContext().SpanID() {
		t.Error("spans are not chained root -> client -> server")
	}
	if client.Status().Code != codes.Unset || server.Status().Code != codes.Unset || len(client.Events())+len(server.Events()) != 0 {
		t.Error("a call without an error left a status or an event")
	}
}

func TestSpanErrors(t *testing.T) {
	boom := errors.New("boom")
	spans, _ := recorded(t, func(ctx context.Context) {
		ctx, endClient := ClientSpan(ctx, "Service9Interface", "Service9_Operation1")
		_, endServer := ServerSpan(ctx, "Service9Interface", "Service9_Operation1")
		endServer(boom)
		endClient(boom)
	})
	client, server := spans[clientName], spans[serverName]
	if client == nil || server == nil {
		t.Fatalf("missing span, got %v", spans)
	}
	if server.Status().Code != codes.Error || server.Status().Description != "boom" || len(server.Events()) != 1 {
		t.Errorf("server: status %v, %d events; want the error status and the error recorded", server.Status(), len(server.Events()))
	}
	if client.Status().Code != codes.Unset || len(client.Events()) != 1 {
		t.Errorf("client: status %v, %d events; want the error recorded only", client.Status(), len(client.Events()))
	}
}

func TestServerSpanAlone(t *testing.T) {
	spans, root := recorded(t, func(ctx context.Context) {
		_, endServer := ServerSpan(ctx, "Service9Interface", "Service9_Operation1")
		endServer(nil)
	})
	if len(spans) != 2 {
		t.Fatalf("want the root and one server span, got %v", spans)
	}
	server := spans[serverName]
	if server == nil || server.SpanKind() != trace.SpanKindServer || server.Parent().SpanID() != root.SpanContext().SpanID() {
		t.Errorf("want a server span under the root, got %v", spans)
	}
}
