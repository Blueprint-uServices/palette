package topology

import (
	"encoding/json"
	"io/ioutil"
	"os"
)

type Outcall struct {
	Probability int    `json:"probability"`
	ServiceName string `json:"service"`
	APIName     string `json:"api"`
	ID          string `json:"id"`
}

type API struct {
	Name     string    `json:"name"`
	ID       string    `json:"id"`
	Calls    int       `json:"calls"`
	Exec     float64   `json:"exec"`
	Outcalls []Outcall `json:"children"`
}

type Service struct {
	Name string `json:"name"`
	APIs []API  `json:"apis"`
}

type Topology struct {
	Services []Service `json:"services"`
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
