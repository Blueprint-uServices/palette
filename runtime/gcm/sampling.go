package gcm

import (
	"context"
	"log"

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
func (n *NoiseSampler) NoOp(ctx context.Context) float64 {
	return n.Dist.Rand()
}

type CausalSampler struct {
	CausalEqn func(baggage *CausalBaggage) float64
	Noise     *NoiseSampler
}

func NewCausalSampler(ctx context.Context, Eqn func(baggage *CausalBaggage) float64, Noise_Mean float64, Noise_Stddev float64) (*CausalSampler, error) {
	ns, err := NewNoiseSampler(ctx, Noise_Mean, Noise_Stddev)
	if err != nil {
		return nil, err
	}
	return &CausalSampler{CausalEqn: Eqn, Noise: ns}, nil
}

func (c *CausalSampler) Rand(ctx context.Context) float64 {
	baggage, err := GetBaggage(ctx)
	if err != nil {
		log.Fatal("Fatal error: failed to get baggage!")
	}
	return c.CausalEqn(baggage) + c.Noise.NoOp(ctx)
}
