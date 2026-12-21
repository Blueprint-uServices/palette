package gcm

import (
	"context"
	"log"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// StateCostCorrection lets a static API make up in its own work for its real calls taking longer or
// shorter than the model's state cost, so the API still takes the model's time. The model's cost is a
// random draw per request, so real and model costs are matched by rank, not request by request.
type StateCostCorrection struct {
	Real  []float64 `json:"real"`
	Model []float64 `json:"model"`
}

func (c *StateCostCorrection) At(realCost float64) float64 {
	realCosts, modelCosts := c.Real, c.Model
	switch {
	case realCost <= realCosts[0]:
		return modelCosts[0]
	case realCost >= realCosts[len(realCosts)-1]:
		return modelCosts[len(modelCosts)-1]
	}
	i := 1
	for realCosts[i] < realCost {
		i++
	}
	if realCosts[i] == realCosts[i-1] {
		return modelCosts[i]
	}
	fraction := (realCost - realCosts[i-1]) / (realCosts[i] - realCosts[i-1])
	return modelCosts[i-1] + fraction*(modelCosts[i]-modelCosts[i-1])
}

const stateCostCorrectionKey = "__state_cost_correction"

func ApplyStateCostCorrection(ctx context.Context, b *CausalBaggage, api, state string, realCost, modelCost float64) {
	correction, slow := 0.0, b.Get(slowKey) == 1
	c := loadStateCostCorrection(api + "|" + state)
	// a slow request's long costs would otherwise be corrected toward the fast requests'
	if slow {
		if cs := loadStateCostCorrection(api + "|" + state + "|slow"); cs != nil {
			c = cs
		}
	}
	if c != nil && len(c.Real) >= 2 && len(c.Real) == len(c.Model) {
		correction = c.At(realCost) - realCost
	}
	b.Set(stateCostCorrectionKey, b.Get(stateCostCorrectionKey)+correction)
	// the recalibrator learns the corrections from these events
	if span := trace.SpanFromContext(ctx); span.IsRecording() {
		span.AddEvent("palette.state_cost", trace.WithAttributes(attribute.String("api", api), attribute.String("state", state),
			attribute.Float64("real_cost_us", realCost), attribute.Float64("model_cost_us", modelCost),
			attribute.Float64("correction_us", correction), attribute.Bool("slow", slow)))
	}
}

func StateCostCorrectionTotal(ctx context.Context) float64 {
	b, err := GetBaggage(ctx)
	if err != nil {
		return 0
	}
	return b.Get(stateCostCorrectionKey)
}

const modelStateCostsKey = "__model_state_costs"

func AddModelStateCost(b *CausalBaggage, cost float64) {
	b.Set(modelStateCostsKey, b.Get(modelStateCostsKey)+cost)
}

func ModelStateCosts(ctx context.Context) float64 {
	baggage, err := GetBaggage(ctx)
	if err != nil {
		log.Fatal("Fatal error: failed to get baggage!")
	}
	return baggage.Get(modelStateCostsKey)
}
