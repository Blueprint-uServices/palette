package gcm

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Window maps a state's real calls window onto the model's (static mode): the composite's window and the model's
// state cost at the same quantile levels, learned by the recalibrator. At interpolates linearly, flat past either end.
type Window struct {
	Composite []float64 `json:"composite"`
	Model     []float64 `json:"model"`
}

func (g *Window) At(x float64) float64 {
	c, m := g.Composite, g.Model
	switch {
	case x <= c[0]:
		return m[0]
	case x >= c[len(c)-1]:
		return m[len(m)-1]
	}
	i := 1
	for c[i] < x {
		i++
	}
	if c[i] == c[i-1] {
		return m[i]
	}
	return m[i-1] + (x-c[i-1])/(c[i]-c[i-1])*(m[i]-m[i-1])
}

// windowAdjustKey sums, over an API call's states, how much its own work changes for its calls' windows.
const windowAdjustKey = "__window_adjust"

// CorrectWindow adds g(window) - window to the API call's own work for a state of api whose calls took window (µs),
// so the state counts as the model's window at the same quantile level; no learned g: nothing. A recording span gets a
// palette.window event with the window, the state's modelled cost and the adjustment.
func CorrectWindow(ctx context.Context, b *CausalBaggage, api, state string, window, cost float64) {
	adjust := 0.0
	if g := loadWindow(api + "|" + state); g != nil && len(g.Composite) >= 2 && len(g.Composite) == len(g.Model) {
		adjust = g.At(window) - window
	}
	b.Set(windowAdjustKey, b.Get(windowAdjustKey)+adjust)
	if span := trace.SpanFromContext(ctx); span.IsRecording() {
		span.AddEvent("palette.window", trace.WithAttributes(attribute.String("api", api), attribute.String("state", state),
			attribute.Float64("window_us", window), attribute.Float64("cost_us", cost), attribute.Float64("adjust_us", adjust)))
	}
}

// WindowAdjust is the API call's adjustment so far (CorrectWindow).
func WindowAdjust(ctx context.Context) float64 {
	b, err := GetBaggage(ctx)
	if err != nil {
		return 0
	}
	return b.Get(windowAdjustKey)
}
