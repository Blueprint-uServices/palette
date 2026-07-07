package gcm

import (
	"context"
	"errors"
)

// CAUSAL_CONTEXT_KEY is the key used to store causal baggage in Go contexts
const CAUSAL_CONTEXT_KEY = "causal_baggage"

// CausalBaggage carries causal variable values through the request context.
// It maps variable names (e.g., "API_latency", "cpu_time") to their observed/predicted values.
// This information flows through the system to enable latency prediction at downstream services.
type CausalBaggage struct {
	Context map[string]float64
}

func NewCausalBaggage() *CausalBaggage {
	return &CausalBaggage{Context: make(map[string]float64)}
}

// Set stores a causal variable value in the baggage.
// Variables are typically latencies or execution times from upstream API calls.
func (c *CausalBaggage) Set(key string, value float64) {
	c.Context[key] = value
}

// Get retrieves a causal variable value from the baggage.
// Returns 0 if the key is not found (as default value for 0 influence).
func (c *CausalBaggage) Get(key string) float64 {
	if v, ok := c.Context[key]; ok {
		return v
	}
	return 0
}

// GetBaggage retrieves the CausalBaggage from a context.
// If no baggage is present, it returns a new empty one (graceful degradation).
// This allows services to work even if no causal context was propagated.
func GetBaggage(ctx context.Context) (*CausalBaggage, error) {
	baggage_val := ctx.Value(CAUSAL_CONTEXT_KEY)
	if baggage_val == nil {
		baggage := NewCausalBaggage()
		return baggage, nil
	}
	baggage, ok := baggage_val.(*CausalBaggage)
	if !ok {
		return nil, errors.New("context has an invalid causal baggage")
	}
	return baggage, nil
}

// SetBaggage stores a CausalBaggage in a context and returns the new context.
// This is used to propagate causal information downstream.
func SetBaggage(ctx context.Context, baggage *CausalBaggage) context.Context {
	return context.WithValue(ctx, CAUSAL_CONTEXT_KEY, baggage)
}
