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

type GCMStateInfo struct {
	State        string               `json:"state"`
	Name         string               `json:"name"`
	Model        string               `json:"model"`
	Mean         float64              `json:"mean"`
	Stddev       float64              `json:"stderr"`
	Intercept    float64              `json:"intercept"`
	ErrMean      float64              `json:"err_mean"`
	ErrStddev    float64              `json:"err_stddev"`
	Quantiles    []float64            `json:"quantiles"`
	Predecessors []GCMPredecessorInfo `json:"predecessors"`
}

type GCMAPIInfo struct {
	Name   string         `json:"name"`
	States []GCMStateInfo `json:"states"`

	// The fields below are the API-level model the fitter produced before models
	// moved into the states. A causal_info file written since carries States and
	// leaves these zero; they remain so the gcm, pfa and regen generators, which
	// were built against the older shape, still compile and still read an older
	// file correctly.
	Model        string               `json:"model,omitempty"`
	Mean         float64              `json:"mean,omitempty"`
	Stddev       float64              `json:"stderr,omitempty"`
	Intercept    float64              `json:"intercept,omitempty"`
	ErrMean      float64              `json:"err_mean,omitempty"`
	ErrStddev    float64              `json:"err_stddev,omitempty"`
	Quantiles    []float64            `json:"quantiles,omitempty"`
	Predecessors []GCMPredecessorInfo `json:"predecessors,omitempty"`
}

type GCMServiceInfo struct {
	Name string       `json:"name"`
	APIs []GCMAPIInfo `json:"apis"`
}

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
