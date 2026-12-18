package gcm

import (
	"context"
	"math"
	"math/rand"
	"strconv"
	"strings"
)

// Chain is the APIs above an invocation in its call chain, outermost first, as
// the ids APIID gives their names.
type Chain []uint32

// The chain travels in the causal baggage. Keys that start with "__" are
// request-scoped; every other key belongs to one API invocation. An invocation
// keeps its own chain under __chain_len and __chain_<i>, and its own id under
// __self. The client wrapper ships the caller's baggage with every call (a
// local call passes it in ctx), and the callee's chain is the caller's chain
// with the caller's __self appended, so a single baggage serves all the calls
// an invocation makes, however many run at once.
const (
	chainLenKey    = "__chain_len"
	chainKeyPrefix = "__chain_"
	selfKey        = "__self"
	slowKey        = "__slow"
)

// APIID is the FNV-1a hash of an API name. Codegen and the runtime agree on it
// without sharing a table. A float64 holds it exactly.
func APIID(name string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	return h
}

// chainOf is the chain an invocation keeps in its baggage.
func chainOf(b *CausalBaggage) Chain {
	b.mu.RLock()
	defer b.mu.RUnlock()
	c := make(Chain, int(b.Context[chainLenKey]))
	for i := range c {
		c[i] = uint32(b.Context[chainKeyPrefix+strconv.Itoa(i)])
	}
	return c
}

// EnterRequest fills the baggage of a new invocation, out, from the baggage it
// was called with, in: its chain is in's chain with in's __self appended, and
// self is recorded for the calls it makes. An in without __self, as the
// workload's call has, starts a request with an empty chain.
func EnterRequest(in, out *CausalBaggage, self uint32) {
	c := chainOf(in)
	in.mu.RLock()
	caller, called := in.Context[selfKey]
	in.mu.RUnlock()
	if called {
		c = append(c, uint32(caller))
	}
	out.Set(chainLenKey, float64(len(c)))
	for i, id := range c {
		out.Set(chainKeyPrefix+strconv.Itoa(i), float64(id))
	}
	out.Set(selfKey, float64(self))
}

// EnterClass passes the request's latent class (slow or fast) from the caller's
// baggage in to this invocation's baggage out. The request's first invocation,
// its entry API, finds no class yet and draws one: slow with probability share.
func EnterClass(in, out *CausalBaggage, share float64) {
	in.mu.RLock()
	slow, set := in.Context[slowKey]
	in.mu.RUnlock()
	if !set && rand.Float64() < share {
		slow = 1
	}
	out.Set(slowKey, slow)
}

// Outgoing is the part of an invocation's baggage its callees read
func Outgoing(b *CausalBaggage) map[string]float64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make(map[string]float64, int(b.Context[chainLenKey])+3)
	for k, v := range b.Context {
		if k == selfKey || k == slowKey || strings.HasPrefix(k, chainKeyPrefix) {
			out[k] = v
		}
	}
	return out
}

// SlowFrom is whether ctx's request drew the slow class.
func SlowFrom(ctx context.Context) bool {
	b, err := GetBaggage(ctx)
	return err == nil && b.Get(slowKey) == 1
}

// ChainFrom is the chain of the invocation whose baggage ctx carries.
func ChainFrom(ctx context.Context) Chain {
	b, err := GetBaggage(ctx)
	if err != nil {
		return nil
	}
	return chainOf(b)
}

// Back is the id k steps up the chain: 1 the caller, 2 the caller's caller.
// 0 when the chain is shorter.
func (c Chain) Back(k int) uint32 {
	if k < 1 || k > len(c) {
		return 0
	}
	return c[len(c)-k]
}

// Has is 1 when id is in the chain, else 0, so it can stand in a linear score.
func (c Chain) Has(id uint32) float64 {
	for _, x := range c {
		if x == id {
			return 1
		}
	}
	return 0
}

// SampleSoftmax returns the index drawn with probability softmax(scores),
// given u uniform in [0, 1).
func SampleSoftmax(u float64, scores []float64) int {
	top := math.Inf(-1)
	for _, s := range scores {
		top = math.Max(top, s)
	}
	total := 0.0
	w := make([]float64, len(scores))
	for i, s := range scores {
		w[i] = math.Exp(s - top)
		total += w[i]
	}
	x := u * total
	for i, wi := range w {
		if x < wi {
			return i
		}
		x -= wi
	}
	return len(scores) - 1
}
