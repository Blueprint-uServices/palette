package gcm

import (
	"encoding/binary"
	"math"
)

// A generated API reports, at the front of its response, the duration in µs
// its models asked for: its states' wall time plus the work it sampled. The
// caller feeds that, not its own wall-clock measurement, to its cost models.
// Its exec is still measured, so the work it sleeps shrinks by whatever the
// runtime added below it (RPC, network, sleep overshoot), and that overhead is
// absorbed where it arises instead of adding up along the call path.
var durationMagic = [4]byte{'P', 'D', 'U', '1'}

const durationLen = 12

// WithDuration writes us at the front of res, the response a call returns,
// growing it only when it is too short to hold the duration.
func WithDuration(res []byte, us float64) []byte {
	if len(res) < durationLen {
		res = append(res, make([]byte, durationLen-len(res))...)
	}
	copy(res, durationMagic[:])
	binary.LittleEndian.PutUint64(res[4:], math.Float64bits(us))
	return res
}

// ReadDuration is the duration a callee reported in resp, or observed when it
// reported none.
func ReadDuration(resp []byte, observed float64) float64 {
	if len(resp) < durationLen || [4]byte(resp[:4]) != durationMagic {
		return observed
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(resp[4:]))
}
