package topology

import (
	"encoding/json"
	"io/ioutil"
	"os"
)

type LinkInfo struct {
	Target            string  `json:"link"`
	IsProbabilityLink bool    `json:"is_probability"`
	Probability       float64 `json:"probability"`
}

type CausalNode struct {
	Name    string     `json:"name"`
	Service string     `json:"service"`
	Links   []LinkInfo `json:"causallinks"`
}

type GCMPredecessorInfo struct {
	Name        string  `json:"name"`
	Coefficient float64 `json:"coeff"`
}

type GCMLocalExecInfo struct {
	Model     string    `json:"model"`
	Mean      float64   `json:"mean"`
	Stddev    float64   `json:"stderr"`
	Quantiles []float64 `json:"quantiles"`
	// ByCaller holds a quantile table per calling API, for callers seen often
	// enough to have their own
	ByCaller map[string][]float64 `json:"by_caller"`
	// ByClass holds the tables of each request class ("0", "1"), for classes
	// seen often enough to have their own
	ByClass map[string]GCMClassNoise `json:"by_class"`
}

// GCMClassNoise is one request class's noise: pooled, and per calling API.
type GCMClassNoise struct {
	Quantiles []float64            `json:"quantiles"`
	ByCaller  map[string][]float64 `json:"by_caller"`
}

type GCMAPIInfo struct {
	Name         string               `json:"name"`
	Model        string               `json:"model"`
	Mean         float64              `json:"mean"`
	Stddev       float64              `json:"stderr"`
	Intercept    float64              `json:"intercept"`
	LocalExec    GCMLocalExecInfo     `json:"local_exec"`
	ErrMean      float64              `json:"err_mean"`
	ErrStddev    float64              `json:"err_stddev"`
	Quantiles    []float64            `json:"quantiles"`
	Predecessors []GCMPredecessorInfo `json:"predecessors"`
	// ByCaller is per calling API, as in GCMLocalExecInfo, for a "normal" model
	ByCaller map[string][]float64 `json:"by_caller"`
	// ByClass is per request class, as in GCMLocalExecInfo, for a "normal" model
	ByClass map[string]GCMClassNoise `json:"by_class"`
}

type GCMServiceInfo struct {
	Name string       `json:"name"`
	APIs []GCMAPIInfo `json:"apis"`
}

// GCMNetworkOverheadInfo is the distribution of an edge's call overhead. How much
// longer a caller waited than its callee worked. Learned per callee API and
// pooled over its callers
type GCMNetworkOverheadInfo struct {
	Name      string    `json:"name"`
	Quantiles []float64 `json:"quantiles"`
}

type GCMInfo struct {
	Services  []GCMServiceInfo         `json:"services"`
	Overheads []GCMNetworkOverheadInfo `json:"overheads"`
}

func ParseGCMInfo(filename string) (*GCMInfo, error) {
	var info GCMInfo

	gcm_info_file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer gcm_info_file.Close()

	bytes, err := ioutil.ReadAll(gcm_info_file)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal([]byte(bytes), &info)
	if err != nil {
		return nil, err
	}

	return &info, nil
}

// GCMTransitionInfo conditions the choice of a state's next state on the call
// chain: option i scores Intercept[i] + Σ_j Weights[i][j]·1[Indicators[j] is
// above in the chain], and the choice is a softmax over the scores. Next names
// a PFA state id, or "__end" for leaving the API.
type GCMTransitionInfo struct {
	State      string      `json:"state"`
	Next       []string    `json:"next"`
	Intercept  []float64   `json:"intercept"`
	Indicators []string    `json:"indicators"`
	Weights    [][]float64 `json:"weights"`
}

type GCMStateAPIInfo struct {
	Name        string              `json:"name"`
	Start       GCMAPIInfo          `json:"start"`
	States      []GCMAPIInfo        `json:"states"`
	Transitions []GCMTransitionInfo `json:"transitions"`
}

type GCMStateServiceInfo struct {
	Name string            `json:"name"`
	APIs []GCMStateAPIInfo `json:"apis"`
}

type GCMStateInfo struct {
	Services  []GCMStateServiceInfo    `json:"services"`
	Overheads []GCMNetworkOverheadInfo `json:"overheads"`
	// Class is the request class the fit found, nil if none
	Class *GCMClassInfo `json:"class"`
}

// GCMClassInfo is a request-wide regime: in a share P of requests, every API
// of Service runs slow together. A request entering at an API of EntryP is
// class 1 with that API's probability; one entering anywhere else is unclassed.
type GCMClassInfo struct {
	Service string             `json:"service"`
	P       float64            `json:"p"`
	EntryP  map[string]float64 `json:"entry_p"`
}

func ParseGCMStateInfo(filename string) (*GCMStateInfo, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var info GCMStateInfo
	err = json.Unmarshal(data, &info)
	return &info, err
}
