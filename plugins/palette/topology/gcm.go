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

type GCMAPIInfo struct {
	Mean   float64 `json:"mean"`
	Stddev float64 `json:"std"`
}

type GCMServiceInfo struct {
	Name string       `json:"name"`
	APIs []GCMAPIInfo `json:"apis"`
}

type GCMInfo struct {
	Services []GCMServiceInfo `json:"services"`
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
