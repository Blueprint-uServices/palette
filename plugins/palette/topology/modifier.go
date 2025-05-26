package topology

import (
	"errors"
	"fmt"
)

type TopologyModifier struct {
	t        *Topology
	graph    map[string]map[string]bool
	services map[string]Service
}

func NewTopologyModifier(topo *Topology) (*TopologyModifier, error) {
	tm := &TopologyModifier{t: topo, graph: make(map[string]map[string]bool), services: make(map[string]Service)}
	err := tm.Init()
	if err != nil {
		return nil, err
	}

	return tm, nil
}

func (tm *TopologyModifier) Init() error {

	// Initialize the service map for tracking service definitions
	for _, s := range tm.t.Services {
		tm.services[s.Name] = s
		// Initialize the service in the graph representation
		tm.graph[s.Name] = make(map[string]bool)
	}

	// Initialize the graph dependency graph
	for name, s := range tm.services {
		v := tm.graph[name]

		for _, api := range s.APIs {
			for _, oc := range api.Outcalls {
				if _, ok := tm.graph[oc.ServiceName]; !ok {
					return errors.New(fmt.Sprintf("Service %s has a dependency on an unknown service %s", s.Name, oc.ServiceName))
				} else {
					if _, ok2 := v[oc.ServiceName]; !ok2 {
						v[oc.ServiceName] = true
					}
				}
			}
		}

		tm.graph[name] = v
	}

	return nil
}

func (tm *TopologyModifier) AddVertex(name string) error {

	if _, ok := tm.graph[name]; ok {
		return errors.New(fmt.Sprintf("Service with name %s already exists", name))
	}
	tm.graph[name] = make(map[string]bool)
	tm.services[name] = Service{Name: name}

	return nil
}

func (tm *TopologyModifier) Remove(name string) error {
	if _, ok := tm.graph[name]; !ok {
		return errors.New(fmt.Sprintf("Service with name %s does not exist", name))
	}

	// TODO: Ensure the ancestors and descendants get correctly connected (esp wrt to outcalls)

	// Delete all the data for the vertex
	delete(tm.graph, name)
	delete(tm.services, name)
	return nil
}

func (tm *TopologyModifier) SetVertexProperty(name string, key string, val float64) error {
	// TODO: Implement this
	return nil
}

func (tm *TopologyModifier) SetEdgeProperty(name string, key string, val float64) error {
	// TODO: Implement this
	return nil
}

func (tm *TopologyModifier) Merge(name1 string, name2 string) error {
	// TODO: Implement this
	return nil
}

func (tm *TopologyModifier) RegenerateUpdatedTopology() (*Topology, error) {
	// TODO: Implement this
	return tm.t, nil
}
