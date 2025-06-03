package gcm

import (
	"context"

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
	// TODO: Get the causal baggage and use it here somehow?

	return n.Dist.Rand()
}
