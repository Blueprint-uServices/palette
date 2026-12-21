package gcm

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func RecordWork(ctx context.Context, api string, model, localExec, request, got float64) {
	// the recalibrator compares these with the span's real duration
	trace.SpanFromContext(ctx).AddEvent("palette.work", trace.WithAttributes(attribute.String("api", api),
		attribute.Float64("model_us", model), attribute.Float64("local_exec_us", localExec),
		attribute.Float64("request_us", request), attribute.Float64("got_us", got)))
}
