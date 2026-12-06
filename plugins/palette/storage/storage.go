// Package storage realizes traced datastore calls as Blueprint workflow services.
package storage

import (
	"crypto/sha256"
	"fmt"
	"go/token"
	"maps"
	"slices"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

// Choice selects a backend and optionally overrides the observed operation.
// Node can refer to a backend already defined by the wiring specification.
type Choice struct {
	Backend   string `json:"backend"`
	Operation string `json:"operation,omitempty"`
	Node      string `json:"node,omitempty"`
}

// Options resolves settings in order from Sites to Stores to Default.
// Custom realizers are registered by the same name used in Choice.Backend.
type Options struct {
	Sites     map[string]Choice       `json:"sites,omitempty"`
	Stores    map[string]Choice       `json:"stores,omitempty"`
	Default   Choice                  `json:"default,omitempty"`
	Realizers map[string]Realizer     `json:"-"`
	Overrides map[string]SiteOverride `json:"-"`
}

// Realizer describes one backend and how to generate its operation methods.
// Generate receives a resolved storage operation. Its method body can use
// ctx, args, and handler.backend, and returns ([]byte, error).
type Realizer struct {
	Interface string
	Modules   map[string]string
	Bind      func(spec wiring.WiringSpec, name string) string
	Generate  func(topology.StorageOperation) (Method, error)
	Setup     func([]topology.StorageOperation) ([]string, error)
}

type Method struct {
	Imports []string
	Body    string
}

// SiteOverride replaces the native method at one site. A Peer is an optional
// native storage site used by the replacement. CallsPeer wires its adapter
// as a dependency and makes PeerReceiver available to the template.
type SiteOverride struct {
	Peer      string
	CallsPeer bool
	Generate  func(SiteMethod) (Method, error)
}

type SiteMethod struct {
	Operation    topology.StorageOperation
	Interface    string
	Native       Method
	Peer         topology.StorageOperation
	PeerReceiver string
}

type Adapter struct {
	Name         string
	Node         string
	AutoBind     bool
	Realizer     Realizer
	Methods      map[string]Method
	Dependencies map[string]bool
	Setup        []string
	operations   []topology.StorageOperation
}

const AdapterPrefix = "palette_datastore_"

type Plan struct {
	Routes   map[string]string
	Adapters map[string]*Adapter
}

func Resolve(topo *topology.Topology, options Options) (Plan, error) {
	plan := Plan{Routes: make(map[string]string), Adapters: make(map[string]*Adapter)}
	builtins := nativeRealizers()
	sites, stores := make(map[string]bool), make(map[string]bool)
	resolved := make(map[string]topology.StorageOperation)
	for _, service := range topo.Services {
		for _, api := range service.APIs {
			if api.Storage == nil {
				continue
			}
			op := *api.Storage
			op.Fields = maps.Clone(op.Fields)
			if !token.IsIdentifier(api.Name) || !token.IsExported(api.Name) {
				return plan, fmt.Errorf("invalid storage API %q", api.Name)
			}
			if sites[api.Name] {
				return plan, fmt.Errorf("duplicate storage API %q", api.Name)
			}
			sites[api.Name], stores[op.Store] = true, true
			choice := options.Default
			if store, ok := options.Stores[op.Store]; ok {
				choice = overlay(choice, store)
			}
			if site, ok := options.Sites[api.Name]; ok {
				choice = overlay(choice, site)
			}
			if choice.Backend == "" || choice.Backend == "simulate" {
				if choice.Operation != "" || choice.Node != "" {
					return plan, fmt.Errorf("storage site %s: operation and node require a native backend", api.Name)
				}
				continue
			}
			realizer, ok := options.Realizers[choice.Backend]
			if !ok {
				realizer = builtins[choice.Backend]
			}
			if realizer.Generate == nil || !token.IsIdentifier(realizer.Interface) {
				return plan, fmt.Errorf("storage site %s: invalid or unknown backend %q", api.Name, choice.Backend)
			}
			if choice.Node == "" && realizer.Bind == nil {
				return plan, fmt.Errorf("storage site %s: backend %q needs an existing node", api.Name, choice.Backend)
			}
			if choice.Operation != "" {
				op.Operation = choice.Operation
			}
			identity := op.Store
			if choice.Node != "" {
				identity = choice.Node
			}
			digest := sha256.Sum256([]byte(identity + "\x00" + choice.Backend + "\x00" + choice.Node))
			name := fmt.Sprintf("%s%x", AdapterPrefix, digest[:8])
			adapter := plan.Adapters[name]
			if adapter == nil {
				adapter = &Adapter{
					Name: name, Node: identity, AutoBind: choice.Node == "", Realizer: realizer,
					Methods: make(map[string]Method), Dependencies: make(map[string]bool),
				}
				plan.Adapters[name] = adapter
			}
			op.Site = api.Name
			adapter.operations = append(adapter.operations, op)
			plan.Routes[api.Name] = name
		}
	}
	for _, site := range slices.Sorted(maps.Keys(options.Sites)) {
		if !sites[site] {
			return plan, fmt.Errorf("storage choice refers to unknown site %q", site)
		}
	}
	for _, store := range slices.Sorted(maps.Keys(options.Stores)) {
		if !stores[store] {
			return plan, fmt.Errorf("storage choice refers to unknown store %q", store)
		}
	}
	if len(sites) == 0 && options.Default.Backend != "" && options.Default.Backend != "simulate" {
		return plan, fmt.Errorf("topology has no storage call sites; regenerate it from traces")
	}
	for _, adapter := range plan.Adapters {
		if adapter.AutoBind {
			adapter.Node = adapter.Name + "_backend"
		}
		for i := range adapter.operations {
			op := &adapter.operations[i]
			op.Store = adapter.Node
			resolved[op.Site] = *op
		}
	}
	for _, site := range slices.Sorted(maps.Keys(options.Overrides)) {
		override := options.Overrides[site]
		if _, ok := resolved[site]; !ok {
			return plan, fmt.Errorf("storage override requires a native backend at site %q", site)
		}
		if override.Generate == nil || (override.CallsPeer && override.Peer == "") {
			return plan, fmt.Errorf("invalid storage override at site %q", site)
		}
		if override.Peer != "" {
			if _, ok := resolved[override.Peer]; !ok || override.Peer == site {
				return plan, fmt.Errorf("storage override at %q needs a different native peer, got %q", site, override.Peer)
			}
		}
		visited := map[string]bool{site: true}
		for current := override; current.CallsPeer; current = options.Overrides[current.Peer] {
			if visited[current.Peer] {
				return plan, fmt.Errorf("storage overrides create a call cycle at %q", current.Peer)
			}
			visited[current.Peer] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(plan.Adapters)) {
		adapter := plan.Adapters[name]
		for _, op := range adapter.operations {
			method, err := adapter.Realizer.Generate(op)
			if err != nil {
				return plan, fmt.Errorf("storage site %s (%s.%s): %w", op.Site, op.Store, op.Collection, err)
			}
			if override, ok := options.Overrides[op.Site]; ok {
				args := SiteMethod{
					Operation: op, Interface: adapter.Realizer.Interface,
					Native: method, Peer: resolved[override.Peer], PeerReceiver: "handler",
				}
				if peer := plan.Routes[override.Peer]; override.CallsPeer && peer != name {
					adapter.Dependencies[peer] = true
					args.PeerReceiver += "." + peer
				}
				method, err = override.Generate(args)
				if err != nil {
					return plan, fmt.Errorf("storage override at %q: %w", op.Site, err)
				}
			}
			adapter.Methods[op.Site] = method
		}
		if adapter.Realizer.Setup != nil {
			setup, err := adapter.Realizer.Setup(adapter.operations)
			if err != nil {
				return plan, fmt.Errorf("prepare storage adapter %s: %w", name, err)
			}
			adapter.Setup = setup
		}
	}
	if err := checkAdapterDependencies(plan.Adapters); err != nil {
		return plan, err
	}

	return plan, nil
}

func checkAdapterDependencies(adapters map[string]*Adapter) error {
	active, done := make(map[string]bool), make(map[string]bool)
	var visit func(string) error
	visit = func(name string) error {
		if active[name] {
			return fmt.Errorf("storage overrides create an adapter dependency cycle at %s", name)
		}
		if done[name] {
			return nil
		}
		active[name] = true
		for peer := range adapters[name].Dependencies {
			if err := visit(peer); err != nil {
				return err
			}
		}
		delete(active, name)
		done[name] = true
		return nil
	}
	for name := range adapters {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

func overlay(base, specific Choice) Choice {
	if specific.Backend != "" && specific.Backend != base.Backend {
		base.Backend = specific.Backend
		base.Node = ""
	}
	if specific.Node != "" {
		base.Node = specific.Node
	}
	if specific.Operation != "" {
		base.Operation = specific.Operation
	}
	if specific.Backend == "simulate" {
		return Choice{Backend: "simulate", Operation: specific.Operation, Node: specific.Node}
	}
	return base
}
