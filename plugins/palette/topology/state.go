package topology

// FSMOutcall represents a service outcall within a specific PFA state.
type FSMOutcall struct {
	// Unique identifier for this outcall (used to link to the API's Outcall definitions)
	Name string `json:"name"`
	// Likelihood (0.0-1.0) that this outcall occurs from the current state
	Probability float64 `json:"probability"`
}

// Transition represents a state transition in the PFA state machine.
// From a given state, the system transitions to the NextState with a certain probability.
type Transition struct {
	// ID of the state to transition to
	NextState string `json:"destination"`
	// Likelihood (0.0-1.0) of this transition occurring
	Probability float64 `json:"probability"`
}

// State represents a single state in a Probabilistic Finite Automaton (PFA).
// PFA states model the possible request execution patterns within an API method.
// From each state, the system can make outcalls to other services and/or transition to different states.
type State struct {
	// Unique identifier for this state (e.g., "start", "intermediate_1")
	ID string `json:"id"`
	// Indicates whether outcalls from this state should be executed concurrently (true) or sequentially (false)
	IsConcurrent bool `json:"isconcurrent"`
	// All possible outcalls that can occur from this state
	Outcalls []FSMOutcall `json:"outcalls"`
	// Number of times this state was entered during the traced execution
	Count int64 `json:"count"`
	// All possible state transitions from this state
	Transitions []Transition `json:"transitions"`
}
