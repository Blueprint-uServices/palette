package gcm

import (
	"context"
	"errors"
)

const CAUSAL_CONTEXT_KEY = "causal_baggage"

type CausalBaggage struct {
	Context map[string]float64
}

func NewCausalBaggage() *CausalBaggage {
	return &CausalBaggage{Context: make(map[string]float64)}
}

func (c *CausalBaggage) Set(key string, value float64) {
	c.Context[key] = value
}

func (c *CausalBaggage) Get(key string) float64 {
	if v, ok := c.Context[key]; ok {
		return v
	}
	return 0
}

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

func SetBaggage(ctx context.Context, baggage *CausalBaggage) context.Context {
	return context.WithValue(ctx, CAUSAL_CONTEXT_KEY, baggage)
}
