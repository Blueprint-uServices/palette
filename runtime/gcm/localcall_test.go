package gcm

import (
	"context"
	"errors"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestLocalCallSpans(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	ctx, root := tp.Tracer("root").Start(context.Background(), "root")

	if _, err := LocalCall(ctx, "Service9Interface", "Service9_Operation1", nil, DoWorkSleep, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	root.End()

	byName := map[string]sdktrace.ReadOnlySpan{}
	for _, s := range rec.Ended() {
		byName[s.Name()] = s
	}
	client := byName["Service9InterfaceClient_Service9_Operation1"]
	server := byName["Service9Interface_GCMServerWrapperInterfaceServer_Service9_Operation1"]
	if client == nil || server == nil {
		t.Fatalf("missing span, got %v", byName)
	}
	if client.SpanKind() != trace.SpanKindClient || server.SpanKind() != trace.SpanKindServer {
		t.Errorf("kinds: client %v, server %v", client.SpanKind(), server.SpanKind())
	}
	if client.InstrumentationScope().Name != "Service9Interface_OTServerWrapperInterface" ||
		server.InstrumentationScope().Name != "Service9Interface_GCMServerWrapperInterface" {
		t.Errorf("library names: %q, %q", client.InstrumentationScope().Name, server.InstrumentationScope().Name)
	}
	if client.Parent().SpanID() != root.SpanContext().SpanID() || server.Parent().SpanID() != client.SpanContext().SpanID() {
		t.Error("spans are not chained root -> client -> server")
	}
}

func TestLocalCallError(t *testing.T) {
	want := errors.New("boom")
	_, got := LocalCall(context.Background(), "XInterface", "X_A", nil, DoWorkSleep, func(context.Context) error { return want })
	if got != want {
		t.Fatalf("got %v, want the call's error", got)
	}
}

func TestLocalCallGap(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	ctx, root := tp.Tracer("root").Start(context.Background(), "root")

	const gap = 2000.0 // µs
	overheads := map[string][]float64{"X_A": {gap, gap}}
	spent, err := LocalCall(ctx, "XInterface", "X_A", overheads, DoWorkMMul, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if spent != gap {
		t.Errorf("returned gap %v, want the %v it spent", spent, gap)
	}
	root.End()

	var client, server sdktrace.ReadOnlySpan
	for _, s := range rec.Ended() {
		switch s.SpanKind() {
		case trace.SpanKindClient:
			client = s
		case trace.SpanKindServer:
			server = s
		}
	}
	if client == nil || server == nil {
		t.Fatal("missing span")
	}
	got := client.EndTime().Sub(client.StartTime()) - server.EndTime().Sub(server.StartTime())
	if got < 1900*time.Microsecond || got > 3*time.Millisecond {
		t.Errorf("client outlasts server by %v, want about %v", got, time.Duration(gap)*time.Microsecond)
	}
	if server.StartTime().Before(client.StartTime()) || server.EndTime().After(client.EndTime()) {
		t.Error("server span is not inside the client span")
	}
	before := server.StartTime().Sub(client.StartTime())
	after := client.EndTime().Sub(server.EndTime())
	if before < 900*time.Microsecond || after < 900*time.Microsecond {
		t.Errorf("gap not split around the server span: before %v, after %v", before, after)
	}
}

func TestLocalSpan(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	ctx, root := tp.Tracer("root").Start(context.Background(), "root")

	if err := LocalSpan(ctx, "Service9Interface", "Service9_Operation1", func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	root.End()

	ended := rec.Ended()
	if len(ended) != 2 {
		t.Fatalf("want the root and one server span, got %d spans", len(ended))
	}
	server := ended[0]
	if server.Name() != "Service9Interface_GCMServerWrapperInterfaceServer_Service9_Operation1" ||
		server.SpanKind() != trace.SpanKindServer || server.Parent().SpanID() != root.SpanContext().SpanID() {
		t.Errorf("got %q (%v) under %v", server.Name(), server.SpanKind(), server.Parent().SpanID())
	}
}
