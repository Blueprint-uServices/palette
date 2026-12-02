package gcm

import (
	"context"
	"errors"
	"log"
	"math/rand"
	"slices"

	"gonum.org/v1/gonum/stat/distuv"
)

type BernoulliSampler struct {
	Dist distuv.Bernoulli
}

func NewBernoulliSampler(ctx context.Context, Probability float64) (*BernoulliSampler, error) {
	return &BernoulliSampler{Dist: distuv.Bernoulli{P: Probability}}, nil
}

func (b *BernoulliSampler) Rand(ctx context.Context) float64 {
	// Hypothetically this could get the baggage from the context to do something
	// but unsure if the Bernoulli sampler needs this at all
	return b.Dist.Rand()
}

// NoiseSampler samples from the learned Noise distribution
// Underlying representation is a normal representation
type NoiseSampler struct {
	Dist distuv.Normal
}

func NewNoiseSampler(ctx context.Context, Mean float64, Stddev float64) (*NoiseSampler, error) {
	return &NoiseSampler{Dist: distuv.Normal{Mu: Mean, Sigma: Stddev}}, nil
}

func (n *NoiseSampler) Rand(ctx context.Context) float64 {
	return n.Dist.Rand()
}

// Noise is a pluggable mechanism for perturbing a CausalSampler's prediction.
type Noise interface {
	Rand(ctx context.Context) float64
}

// EmpiricalNoise samples by inverse-CDF interpolation over a fixed quantile table.
type EmpiricalNoise struct {
	Quantiles []float64 // Quantiles[i] is the value at percentile i/(len-1)
}

func NewEmpiricalNoise(quantiles []float64) (*EmpiricalNoise, error) {
	if len(quantiles) < 2 {
		return nil, errors.New("empirical noise needs at least 2 quantile points")
	}
	return &EmpiricalNoise{Quantiles: quantiles}, nil
}

func (e *EmpiricalNoise) Rand(ctx context.Context) float64 {
	return sampleQuantiles(e.Quantiles)
}

func sampleQuantiles(q []float64) float64 {
	pos := rand.Float64() * float64(len(q)-1)
	i := int(pos)
	if i >= len(q)-1 {
		return q[len(q)-1]
	}
	frac := pos - float64(i)
	return q[i] + frac*(q[i+1]-q[i])
}

func SampleOverhead(tables map[string][]float64, name string) float64 {
	q, ok := tables[name]
	if !ok || len(q) < 2 {
		return 0
	}
	return sampleQuantiles(q)
}

// slowOverheadSuffix keys a callee's overhead in slow requests; codegen writes the same suffix.
const slowOverheadSuffix = "__slow"

// SampleOverheadIn is SampleOverhead from the callee's slow table in a slow request, where the fit has one.
func SampleOverheadIn(ctx context.Context, tables map[string][]float64, name string) float64 {
	if q, ok := tables[name+slowOverheadSuffix]; ok && len(q) >= 2 && SlowFrom(ctx) {
		return sampleQuantiles(q)
	}
	return SampleOverhead(tables, name)
}

// ZeroNoise adds nothing - the causal equation's prediction is used as-is.
type ZeroNoise struct{}

func (ZeroNoise) Rand(ctx context.Context) float64 { return 0 }

// NewNoise builds the configured noise mechanism. Complementary params are ignored by
// mechanisms that don't use them (e.g. "none").
func NewNoise(ctx context.Context, mechanism string, Mean float64, Stddev float64, Quantiles []float64) (Noise, error) {
	switch mechanism {
	case "gaussian":
		return NewNoiseSampler(ctx, Mean, Stddev)
	case "empirical":
		return NewEmpiricalNoise(Quantiles)
	case "none":
		return ZeroNoise{}, nil
	default:
		return nil, errors.New("unknown noise mechanism: " + mechanism + ". Valid options are: gaussian, none")
	}
}

type CausalSampler struct {
	CausalEqn            func(baggage *CausalBaggage) float64
	Noise                Noise
	LocalExec            Noise
	LocalExecCoefficient float64
	// NoiseScale, if set, multiplies the noise: for a concurrent state, whose
	// noise is the share of the way its cost sits from max(calls) to Σ calls,
	// it is Σ - max
	NoiseScale func(baggage *CausalBaggage) float64
}

func NewCausalSampler(
	ctx context.Context,
	Eqn func(baggage *CausalBaggage) float64,
	NoiseMechanism string,
	Noise_Mean float64,
	Noise_Stddev float64,
	Noise_Qunatiles []float64,
	LocaExec_Noise_Mean float64,
	LocaExec_Noise_Stddev float64,
	LocalExec_Noise_Quantiles []float64,
	LocalExec_Noise_Coefficient float64,
) (*CausalSampler, error) {
	n, err := NewNoise(ctx, NoiseMechanism, Noise_Mean, Noise_Stddev, Noise_Qunatiles)
	if err != nil {
		return nil, err
	}
	l_n, err := NewNoise(ctx, NoiseMechanism, LocaExec_Noise_Mean, LocaExec_Noise_Stddev, LocalExec_Noise_Quantiles)
	if err != nil {
		return nil, err
	}
	return &CausalSampler{CausalEqn: Eqn, Noise: n, LocalExec: l_n, LocalExecCoefficient: LocalExec_Noise_Coefficient}, nil
}

func (c *CausalSampler) Rand(ctx context.Context) float64 {
	baggage, err := GetBaggage(ctx)
	if err != nil {
		log.Fatal("Fatal error: failed to get baggage!")
	}
	scale := 1.0
	if c.NoiseScale != nil {
		scale = c.NoiseScale(baggage)
	}
	return c.CausalEqn(baggage) + scale*c.Noise.Rand(ctx) + (c.LocalExecCoefficient * c.LocalExec.Rand(ctx))
}

func NewStateSampler(ctx context.Context, Eqn func(baggage *CausalBaggage) float64, NoiseMechanism string, Noise_Mean float64, Noise_Stddev float64, Noise_Quantiles []float64) (*CausalSampler, error) {
	n, err := NewNoise(ctx, NoiseMechanism, Noise_Mean, Noise_Stddev, Noise_Quantiles)
	if err != nil {
		return nil, err
	}
	return &CausalSampler{CausalEqn: Eqn, Noise: n, LocalExec: ZeroNoise{}}, nil
}

// QuantileTerm is one term of ChainQuantiles: Quantiles are added when the
// API Back steps up the chain (1 the caller, 2 the grandparent) has id ID.
// Back 0 is any caller; a Slow term applies only in a slow request.
type QuantileTerm struct {
	ID        uint32
	Back      int
	Slow      bool
	Quantiles []float64
}

// ChainQuantiles samples a quantile-coefficient equation,
//
//	x = Base(u) + Σ_j Terms[j].Quantiles(u) · 1[term j's API is at its place in the chain]
//
// so who called an invocation can change the whole shape of its distribution,
// not only its location. Terms share the quantile grid of Base. Summed terms
// can cross, so the invocation's quantiles are sorted before sampling.
type ChainQuantiles struct {
	Base  []float64
	Terms []QuantileTerm
}

func (q *ChainQuantiles) Rand(ctx context.Context) float64 {
	chain := ChainFrom(ctx)
	slow := SlowFrom(ctx)
	var v []float64
	for _, t := range q.Terms {
		if (t.Back != 0 && chain.Back(t.Back) != t.ID) || (t.Slow && !slow) {
			continue
		}
		if v == nil {
			v = slices.Clone(q.Base)
		}
		for i := range v {
			v[i] += t.Quantiles[i]
		}
	}
	if v == nil {
		return sampleQuantiles(q.Base)
	}
	slices.Sort(v)
	return sampleQuantiles(v)
}

// childrenKey sums, over an API call's states, the latency its children took in the model.
const childrenKey = "__children"

// AddChildren adds a state's modelled cost to the API call's children: the whole window its calls
// take in the model (for concurrent calls their stagger as well as the longest), so the own part
// static mode sleeps keeps none of it while the real calls run that window themselves.
func AddChildren(b *CausalBaggage, cost float64) {
	b.Set(childrenKey, b.Get(childrenKey)+cost)
}

// Children is the model latency of the API call's children so far (AddChildren).
func Children(ctx context.Context) float64 {
	baggage, err := GetBaggage(ctx)
	if err != nil {
		log.Fatal("Fatal error: failed to get baggage!")
	}
	return baggage.Get(childrenKey)
}
