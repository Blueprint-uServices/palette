package gcm

import (
	"context"
	"errors"
	"log"
	"math/rand"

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

// CallerNoise draws from the table of the API that made the call, the last
// id in the chain, and from Default for any other caller.
type CallerNoise struct {
	Default  Noise
	ByCaller map[uint32]Noise
}

func (c *CallerNoise) Rand(ctx context.Context) float64 {
	if chain := ChainFrom(ctx); len(chain) > 0 {
		if n, ok := c.ByCaller[chain[len(chain)-1]]; ok {
			return n.Rand(ctx)
		}
	}
	return c.Default.Rand(ctx)
}

// WithCallerQuantiles wraps def with per-caller empirical tables, keyed by
// APIID of the caller. Only the empirical mechanism has tables to switch.
func WithCallerQuantiles(mechanism string, def Noise, tables map[uint32][]float64) (Noise, error) {
	if mechanism != "empirical" || len(tables) == 0 {
		return def, nil
	}
	c := &CallerNoise{Default: def, ByCaller: make(map[uint32]Noise, len(tables))}
	for id, q := range tables {
		n, err := NewEmpiricalNoise(q)
		if err != nil {
			return nil, err
		}
		c.ByCaller[id] = n
	}
	return c, nil
}

// ClassNoise draws from the noise of the request's class, and from Default,
// the pooled noise, for an unclassed request.
type ClassNoise struct {
	Default Noise
	ByClass []Noise
}

func (c *ClassNoise) Rand(ctx context.Context) float64 {
	if k := ClassFrom(ctx); k >= 0 && k < len(c.ByClass) {
		return c.ByClass[k].Rand(ctx)
	}
	return c.Default.Rand(ctx)
}

// ClassTables are one class's empirical tables: pooled, and per caller as in
// WithCallerQuantiles. Empty Quantiles leave that class on the pooled noise.
type ClassTables struct {
	Quantiles []float64
	ByCaller  map[uint32][]float64
}

// WithClassQuantiles wraps def with per-class tables, indexed by class. Only
// the empirical mechanism has tables to switch.
func WithClassQuantiles(mechanism string, def Noise, tables []ClassTables) (Noise, error) {
	if mechanism != "empirical" || len(tables) == 0 {
		return def, nil
	}
	c := &ClassNoise{Default: def, ByClass: make([]Noise, len(tables))}
	for i, t := range tables {
		if len(t.Quantiles) == 0 {
			c.ByClass[i] = def
			continue
		}
		n, err := NewEmpiricalNoise(t.Quantiles)
		if err != nil {
			return nil, err
		}
		if c.ByClass[i], err = WithCallerQuantiles(mechanism, n, t.ByCaller); err != nil {
			return nil, err
		}
	}
	return c, nil
}
