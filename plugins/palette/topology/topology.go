package topology

import (
	"encoding/json"
	"io/ioutil"
	"os"
)

// Outcall represents a service-to-service call that can occur within an API method.
type Outcall struct {
	// Likelihood (0-100) that this outcall occurs
	Probability int `json:"probability"`
	// Name of the target service
	ServiceName string `json:"service"`
	// Name of the API method being called on the target service
	APIName string `json:"api"`
	// Unique identifier for this outcall within the API
	ID string `json:"id"`
}

// API represents a single API method within a service.
type API struct {
	// API method name
	Name string `json:"name"`
	// Unique identifier for this API
	ID string `json:"id"`
	// Total number of times this API was invoked in the traced execution
	Calls int `json:"calls"`
	// Average execution time in microseconds (excluding outcall latency)
	Exec float64 `json:"exec"`
	// All possible service-to-service calls made by this API
	Outcalls []Outcall `json:"children"`
	// Probabilistic Finite Automata states for modeling request flow patterns (optional)
	PFA []State `json:"pfa"`
	// Graphical Causal Model nodes for latency causality modeling (optional)
	GCM []CausalNode `json:"gcm"`
}

// Service represents a microservice with one or more API methods.
type Service struct {
	// Service identifier
	Name string `json:"name"`
	// API methods provided by this service
	APIs []API `json:"apis"`
}

// Topology represents the complete system topology, containing all services and their APIs.
type Topology struct {
	// All services in the system
	Services []Service `json:"services"`
}

// WriteToFile Serializes the Topology to a JSON file with indentation for readability.
func (t *Topology) WriteToFile(filename string) error {
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR, os.ModePerm)
	if err != nil {
		return err
	}
	defer file.Close()

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")

	err = encoder.Encode(t)

	return err
}

// ParseTopology reads and deserializes a Topology from a JSON file.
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
