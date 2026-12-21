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
	Model     string            `json:"model"`
	Mean      float64           `json:"mean"`
	Stddev    float64           `json:"stderr"`
	Quantiles []float64         `json:"quantiles"`
	Base      []float64         `json:"base,omitempty"`
	Terms     []GCMQuantileTerm `json:"terms,omitempty"`
}

// GCMQuantileTerm is one term of a quantile-coefficient equation: its
// quantiles are added, point by point, to the base quantiles when the API
// Back steps up the call chain (1 the caller, 2 the grandparent) is API.
// Back 0 is any caller; a Slow term applies only in a slow request.
type GCMQuantileTerm struct {
	API       string    `json:"api"`
	Back      int       `json:"back"`
	Slow      bool      `json:"slow,omitempty"`
	Quantiles []float64 `json:"quantiles"`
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
	Base         []float64            `json:"base,omitempty"`
	Terms        []GCMQuantileTerm    `json:"terms,omitempty"`
}

type GCMServiceInfo struct {
	Name string       `json:"name"`
	APIs []GCMAPIInfo `json:"apis"`
}

// GCMNetworkOverheadInfo is the distribution of an edge's call overhead. How much
// longer a caller waited than its callee worked. Learned per callee API and
// pooled over its callers
type GCMNetworkOverheadInfo struct {
	Name          string    `json:"name"`
	Quantiles     []float64 `json:"quantiles"`
	SlowQuantiles []float64 `json:"slow_quantiles,omitempty"` // the overhead in slow requests, fit only with --latent_class_hops; Quantiles is then the overhead in fast requests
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
	Services   []GCMStateServiceInfo    `json:"services"`
	Overheads  []GCMNetworkOverheadInfo `json:"overheads"`
	SlowShares map[string]float64       `json:"slow_shares,omitempty"` // per entry API: the share of its requests that are slow; empty: no latent class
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
