package gcm

import (
	"context"
	"log"

	"gonum.org/v1/gonum/stat/distuv"
)

// BernoulliSampler samples from a Bernoulli distribution (probability p of success).
// Used for probabilistic sampling decisions at runtime.
type BernoulliSampler struct {
	Dist distuv.Bernoulli
}

func NewBernoulliSampler(ctx context.Context, Probability float64) (*BernoulliSampler, error) {
	return &BernoulliSampler{Dist: distuv.Bernoulli{P: Probability}}, nil
}

// Rand samples from the Bernoulli distribution.
// Returns 0 or 1 based on the configured probability p.
// The ctx parameter is passed so callers can provide request-scoped context
// (cancellation, deadline, or causal baggage). The current implementation
// does not consult ctx, but it is available for future contextual sampling.
func (b *BernoulliSampler) Rand(ctx context.Context) float64 {
	// Could hypothetically get the baggage from context for adaptive sampling
	// but unclear if Bernoulli sampler needs this
	return b.Dist.Rand()
}

// NoiseSampler samples from a learned noise distribution (additive noise for causal models).
// The noise distribution is assumed to be normal, making it suitable for linear causal models.
// It represents unexplained variance in the causal relationships or random fluctuations.
type NoiseSampler struct {
	Dist distuv.Normal
}

func NewNoiseSampler(ctx context.Context, Mean float64, Stddev float64) (*NoiseSampler, error) {
	return &NoiseSampler{Dist: distuv.Normal{Mu: Mean, Sigma: Stddev}}, nil
}

// Rand samples from the noise distribution.
func (n *NoiseSampler) Rand(ctx context.Context) float64 {
	return n.Dist.Rand()
}

// CausalSampler implements sampling from a complete causal model.
// It combines a causal equation (deterministic function of predecessors) with additive noise.
// Formula: latency = CausalEqn(baggage) + Noise
// This allows runtime prediction of latencies based on observed predecessor values.
type CausalSampler struct {
	// CausalEqn is the deterministic causal equation that takes baggage (predecessor values)
	// and returns the deterministic component of the latency
	CausalEqn func(baggage *CausalBaggage) float64
	// Noise is the stochastic component added to the causal equation output
	Noise *NoiseSampler
}

func NewCausalSampler(ctx context.Context, Eqn func(baggage *CausalBaggage) float64, Noise_Mean float64, Noise_Stddev float64) (*CausalSampler, error) {
	ns, err := NewNoiseSampler(ctx, Noise_Mean, Noise_Stddev)
	if err != nil {
		return nil, err
	}
	return &CausalSampler{CausalEqn: Eqn, Noise: ns}, nil
}

// Rand samples from the complete causal model.
// It:
// 1. Retrieves causal baggage from context (predecessor latencies)
// 2. Evaluates the causal equation with the baggage
// 3. Adds a noise sample
// 4. Returns the predicted latency value
// This method uses ctx meaningfully to obtain the baggage via GetBaggage.
func (c *CausalSampler) Rand(ctx context.Context) float64 {
	baggage, err := GetBaggage(ctx)
	if err != nil {
		log.Fatal("Fatal error: failed to get baggage!")
	}
	return c.CausalEqn(baggage) + c.Noise.Rand(ctx)
}
