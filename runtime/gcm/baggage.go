package gcm

import (
	"context"
	"errors"
	"maps"
	"sync"
)

const CAUSAL_CONTEXT_KEY = "causal_baggage"

type CausalBaggage struct {
	mu      sync.RWMutex
	Context map[string]float64
}

func NewCausalBaggage() *CausalBaggage {
	return &CausalBaggage{Context: make(map[string]float64)}
}

func (c *CausalBaggage) Set(key string, value float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Context[key] = value
}

func (c *CausalBaggage) Get(key string) float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if v, ok := c.Context[key]; ok {
		return v
	}
	return 0
}

func (c *CausalBaggage) Branch() *CausalBaggage {
	branched := NewCausalBaggage()
	branched.Context = c.Serialize()
	return branched
}

func (c *CausalBaggage) Serialize() map[string]float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	copied := make(map[string]float64, len(c.Context))
	maps.Copy(copied, c.Context)
	return copied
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

// CopyBaggage branches the baggage currently in ctx. Generated API methods use
// this instead of GetBaggage so that every invocation owns its map.
//
// This guards against data races in scenarios where we have multiple PFAs executing concurrently (e.g. merge based downscaling)
func CopyBaggage(ctx context.Context) (*CausalBaggage, error) {
	existing, err := GetBaggage(ctx)
	if err != nil {
		return nil, err
	}
	return existing.Branch(), nil
}

func SetBaggage(ctx context.Context, baggage *CausalBaggage) context.Context {
	return context.WithValue(ctx, CAUSAL_CONTEXT_KEY, baggage)
}

const OUTGOING_CONTEXT_KEY = "causal_outgoing"

func WithOutgoing(ctx context.Context, outgoing map[string]float64) context.Context {
	return context.WithValue(ctx, OUTGOING_CONTEXT_KEY, outgoing)
}

// OutgoingOf is the map set by WithOutgoing, else a copy of the whole baggage; it is only read.
func OutgoingOf(ctx context.Context) map[string]float64 {
	if outgoing, ok := ctx.Value(OUTGOING_CONTEXT_KEY).(map[string]float64); ok {
		return outgoing
	}
	baggage, _ := GetBaggage(ctx)
	return baggage.Serialize()
}

const REPLY_CONTEXT_KEY = "causal_reply"

// WithReply gives each call its own reply baggage, so concurrent calls don't collide.
func WithReply(ctx context.Context) (context.Context, *CausalBaggage) {
	reply := NewCausalBaggage()
	return context.WithValue(ctx, REPLY_CONTEXT_KEY, reply), reply
}

func GetReply(ctx context.Context) *CausalBaggage {
	reply, _ := ctx.Value(REPLY_CONTEXT_KEY).(*CausalBaggage)
	return reply
}
