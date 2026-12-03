package gcm

import (
	"context"
	"sort"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Window maps a state's real calls window onto the model's (static mode): the composite's window and the model's
// state cost at the same quantile levels, learned by the recalibrator. At interpolates linearly, flat past either end.
// Composite is only the starting axis: once windowRing windows were seen, it is the quantiles of the last windowRing
// real windows, refreshed every windowRefresh, so a window is ranked against the network it ran on.
type Window struct {
	Composite []float64 `json:"composite"`
	Model     []float64 `json:"model"`

	mu   sync.Mutex
	ring []float64
	seen int
}

const (
	windowRing    = 1000 // real windows the live axis is taken from
	windowRefresh = 100  // windows between refreshes of the live axis
)

// observe adds a real window to the ring and, every windowRefresh once the ring is full, retakes Composite from it at
// as many quantile levels as it has, linear between order statistics (numpy's default). Callers hold mu.
func (g *Window) observe(x float64) {
	if len(g.ring) < windowRing {
		g.ring = append(g.ring, x)
	} else {
		g.ring[g.seen%windowRing] = x
	}
	g.seen++
	if len(g.ring) < windowRing || g.seen%windowRefresh != 0 {
		return
	}
	sorted := append([]float64(nil), g.ring...)
	sort.Float64s(sorted)
	axis := make([]float64, len(g.Composite))
	for i := range axis {
		pos := float64(i) / float64(len(axis)-1) * float64(len(sorted)-1)
		lo := int(pos)
		if lo == len(sorted)-1 {
			axis[i] = sorted[lo]
			continue
		}
		axis[i] = sorted[lo] + (pos-float64(lo))*(sorted[lo+1]-sorted[lo])
	}
	g.Composite = axis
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
// so the state counts as the model's window at the same quantile level (ranked on the live axis); no learned g: nothing.
// A slow request (its request level) has its own g, onto the model's windows in slow requests (api|state|slow), so its
// window is slow with its own work as in the model; without one, the request's g. A recording span gets a palette.window
// event with the window, the state's modelled cost, the adjustment and the level.
func CorrectWindow(ctx context.Context, b *CausalBaggage, api, state string, window, cost float64) {
	adjust, slow := 0.0, b.Get(slowKey) == 1
	g := loadWindow(api + "|" + state)
	if slow {
		if gs := loadWindow(api + "|" + state + "|slow"); gs != nil {
			g = gs
		}
	}
	if g != nil && len(g.Composite) >= 2 && len(g.Composite) == len(g.Model) {
		g.mu.Lock()
		g.observe(window)
		adjust = g.At(window) - window
		g.mu.Unlock()
	}
	b.Set(windowAdjustKey, b.Get(windowAdjustKey)+adjust)
	if span := trace.SpanFromContext(ctx); span.IsRecording() {
		span.AddEvent("palette.window", trace.WithAttributes(attribute.String("api", api), attribute.String("state", state),
			attribute.Float64("window_us", window), attribute.Float64("cost_us", cost), attribute.Float64("adjust_us", adjust), attribute.Bool("slow", slow)))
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
