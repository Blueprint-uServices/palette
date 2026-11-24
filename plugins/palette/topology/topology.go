package topology

import (
	"encoding/json"
	"io/ioutil"
	"os"
)

type Outcall struct {
	Probability    int    `json:"probability"`
	ServiceName    string `json:"service"`
	APIName        string `json:"api"`
	ID             string `json:"id"`
	InjectOverhead bool   `json:"inject_overhead,omitempty"`
	Origin         string `json:"origin,omitempty"` // callee's service before merging, on edges merging made local
}

type API struct {
	Name     string       `json:"name"`
	ID       string       `json:"id"`
	Origin   string       `json:"origin,omitempty"` // API's service before any merge
	Calls    int          `json:"calls"`
	Exec     float64      `json:"exec"`
	Outcalls []Outcall    `json:"children"`
	PFA      []State      `json:"pfa"`
	GCM      []CausalNode `json:"gcm"`
}

type Service struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	APIs     []API  `json:"apis"`
}

type Topology struct {
	Services []Service `json:"services"`
}

func (t *Topology) WriteToFile(filename string) error {
	file, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")

	err = encoder.Encode(t)

	return err
}

func ParseTopology(filename string) (*Topology, error) {
	var topology Topology

	topo_file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer topo_file.Close()

	bytes, err := ioutil.ReadAll(topo_file)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal([]byte(bytes), &topology)
	if err != nil {
		return nil, err
	}

	return &topology, nil
}
