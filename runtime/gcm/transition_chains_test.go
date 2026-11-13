package gcm

import (
	"context"
	"hash/fnv"
	"math"
	"math/rand"
	"slices"
	"testing"
)

func TestAPIIDMatchesFNV(t *testing.T) {
	for _, name := range []string{"", "x", "Service23_Operation48"} {
		h := fnv.New32a()
		h.Write([]byte(name))
		if APIID(name) != h.Sum32() {
			t.Fatalf("APIID(%q) = %d, fnv32a = %d", name, APIID(name), h.Sum32())
		}
	}
}

// enter does what a generated API does on entry: it starts its own baggage
// from the one ctx carries (its caller's, or none for a new request).
func enter(ctx context.Context, self uint32) context.Context {
	in, _ := GetBaggage(ctx)
	out := NewCausalBaggage()
	EnterRequest(in, out, self)
	return SetBaggage(ctx, out)
}

// remote does what the GCM wrappers do with a remote call: the callee gets a
// copy of the caller's baggage in a fresh ctx.
func remote(ctx context.Context) context.Context {
	b, _ := GetBaggage(ctx)
	shipped := NewCausalBaggage()
	for k, v := range b.Serialize() {
		shipped.Set(k, v)
	}
	return SetBaggage(context.Background(), shipped)
}

// withChain is the ctx of an invocation whose chain is c.
func withChain(c Chain) context.Context {
	ctx := context.Background()
	for _, id := range c {
		ctx = enter(ctx, id)
	}
	return enter(ctx, 999)
}

func TestChainThroughBaggage(t *testing.T) {
	a := enter(context.Background(), 1) // the workload calls A
	b := enter(a, 2)                    // A calls B locally
	c := enter(remote(b), 3)            // B calls C remotely
	again := enter(remote(c), 1)        // C calls A again
	for _, tc := range []struct {
		ctx  context.Context
		want Chain
	}{{a, Chain{}}, {b, Chain{1}}, {c, Chain{1, 2}}, {again, Chain{1, 2, 3}}} {
		if got := ChainFrom(tc.ctx); !slices.Equal(got, tc.want) {
			t.Fatalf("chain %v, want %v", got, tc.want)
		}
	}
	// an invocation is not above itself: only the second A has A in its chain
	if ChainFrom(a).Has(1) != 0 || ChainFrom(again).Has(1) != 1 {
		t.Fatal("an API's own id leaked into its chain")
	}
	if ChainFrom(context.Background()) == nil || len(ChainFrom(context.Background())) != 0 {
		t.Fatal("a ctx without baggage must give an empty chain")
	}
}

func TestSampleSoftmax(t *testing.T) {
	scores := []float64{0, 1, -1}
	var total float64
	for _, s := range scores {
		total += math.Exp(s)
	}
	counts := make([]int, len(scores))
	r := rand.New(rand.NewSource(1))
	const n = 200000
	for i := 0; i < n; i++ {
		counts[SampleSoftmax(r.Float64(), scores)]++
	}
	for i, s := range scores {
		want := math.Exp(s) / total
		if got := float64(counts[i]) / n; math.Abs(got-want) > 0.005 {
			t.Fatalf("option %d drawn %.4f, want %.4f", i, got, want)
		}
	}
}

func TestChainQuantiles(t *testing.T) {
	q := &ChainQuantiles{Base: []float64{10, 20}, Terms: []QuantileTerm{{ID: 7, Back: 1, Quantiles: []float64{100, 100}}, {ID: 9, Back: 2, Quantiles: []float64{0, -50}}}}
	draw := func(c Chain) (lo, hi float64) {
		ctx := withChain(c)
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 0; i < 2000; i++ {
			v := q.Rand(ctx)
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
		return
	}
	if lo, hi := draw(Chain{1, 2}); lo < 10 || hi > 20 {
		t.Fatalf("no term active: [%v, %v]", lo, hi)
	}
	if lo, hi := draw(Chain{1, 7}); lo < 110 || hi > 120 {
		t.Fatalf("caller term: [%v, %v]", lo, hi)
	}
	// caller 7 and grandparent 9: 110, 70 crosses and is sorted to 70, 110
	if lo, hi := draw(Chain{9, 7}); lo < 70 || hi > 110 {
		t.Fatalf("both terms: [%v, %v]", lo, hi)
	}
}
