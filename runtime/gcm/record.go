package gcm

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// RecordWork adds a palette.work event to the span in ctx with the books of one call of api (µs):
// its model latency (what the model asks it to take, its children's reported model latencies
// as inputs), its own part of that, the work it requested and the work it got.
func RecordWork(ctx context.Context, api string, model, ownPart, request, got float64) {
	trace.SpanFromContext(ctx).AddEvent("palette.work", trace.WithAttributes(attribute.String("api", api),
		attribute.Float64("model_us", model), attribute.Float64("own_part_us", ownPart),
		attribute.Float64("request_us", request), attribute.Float64("got_us", got)))
}
