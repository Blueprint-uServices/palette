package gcm

import "context"

// An API replies with its model target in µs; callers feed that, not their
// wall-clock measurement, to their cost models.
const durationKey = "__duration"

func ReportDuration(ctx context.Context, us float64) {
	if reply := GetReply(ctx); reply != nil {
		reply.Set(durationKey, us)
	}
}

func ReadDuration(reply *CausalBaggage, observed float64) float64 {
	reply.mu.RLock()
	defer reply.mu.RUnlock()
	if us, ok := reply.Context[durationKey]; ok {
		return us
	}
	return observed
}
