package topology

type FSMOutcall struct {
	Name        string  `json:"name"`
	Probability float64 `json:"probability"`
}

type Transition struct {
	NextState   string  `json:"destination"`
	Probability float64 `json:"probability"`
}

type State struct {
	ID           string       `json:"id"`
	IsConcurrent bool         `json:"isconcurrent"`
	Outcalls     []FSMOutcall `json:"outcalls"`
	Count        int64        `json:"count"`
	Transitions  []Transition `json:"transitions"`
	GCM          []CausalNode `json:"gcm,omitempty"`
}
