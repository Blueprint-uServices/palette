package specs

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/blueprint-uservices/palette/plugins/aletheia"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var faults_file_ptr = flag.String("faults_file", "./analysis/faults.json", "Where to write the ledger of injected faults, as defined in palette_results/analysis/alibaba/SCORING.md")

type faultSite struct {
	Site        string   `json:"site"`        // storage site ID, the storage API's name
	Service     string   `json:"service"`     // service the storage API belongs to
	Callers     []string `json:"callers"`     // service.API that call the site
	Adapter     string   `json:"adapter"`     // generated storage adapter
	Store       string   `json:"store"`       // backend node
	Collection  string   `json:"collection"`  //
	Operation   string   `json:"operation"`   // after the storage choices
	File        string   `json:"file"`        // generated file of the adapter
	Line        int      `json:"line"`        // line of the site's method; 0 if absent
	Entrypoints []string `json:"entrypoints"` // entry APIs whose calls reach the site
}

type prerequisite struct {
	Description string   `json:"description"`
	Holds       bool     `json:"holds"`
	Sites       []string `json:"sites"` // sites that satisfy it
}

type fault struct {
	ID           string        `json:"id"`
	Pattern      string        `json:"pattern"`
	Rule         aletheia.Rule `json:"rule"` // as given in the storage choices
	Site         faultSite     `json:"site"`
	Peer         faultSite     `json:"peer"`
	PeerCallLine int           `json:"peer_call_line"` // line of the peer call in the site's method; 0 if absent
	Prerequisite *prerequisite `json:"prerequisite"`   // nil for patterns that are not scored
}

// Mirrors the generator's service naming (palette.getSanitizedServiceName).
func sanitizedService(s string) string {
	s = strings.ReplaceAll(s, "unknown_service:", "")
	s = strings.TrimSuffix(s, "_proc")
	s = strings.TrimSuffix(s, "_process")
	return strings.ToLower(s)
}

// writeFaults writes one ledger entry per violation rule. entries are the
// services the analysis spec deploys over HTTP: all their methods are
// Aletheia's entry points.
func writeFaults(topo *topology.Topology, setup *storageSetup, entries []string, workflowDir string) error {
	var rules []aletheia.Rule
	routes := map[string]string{}
	if setup != nil {
		rules, routes = setup.rules, setup.plan.Routes
	}

	ops := map[string]topology.StorageOperation{} // storage site -> operation as generated
	owner := map[string]string{}                  // storage site -> service
	callers := map[string][]string{}              // storage site -> caller APIs
	edges := map[string][]string{}                // node -> nodes it calls; a node is service.API or site:<site>
	isEntry := map[string]bool{}
	for _, e := range entries {
		isEntry[e] = true
	}
	var starts []string
	for _, service := range topo.Services {
		name := sanitizedService(service.Name)
		for _, api := range service.APIs {
			node := name + "." + api.Name
			if isEntry[name] {
				starts = append(starts, node)
			}
			if api.Storage != nil {
				if adapter, ok := routes[api.Name]; ok {
					op := resolvedOperation(*api.Storage, api.Name, setup)
					op.Store = setup.plan.Adapters[adapter].Node
					ops[api.Name] = op
					owner[api.Name] = name
					if isEntry[adapter] { // an adapter no service calls
						starts = append(starts, "site:"+api.Name)
					}
				}
			}
			for _, call := range api.Outcalls {
				if _, ok := routes[call.APIName]; ok {
					edges[node] = append(edges[node], "site:"+call.APIName)
					callers[call.APIName] = append(callers[call.APIName], node)
				} else {
					edges[node] = append(edges[node], sanitizedService(call.ServiceName)+"."+call.APIName)
				}
			}
		}
	}
	for _, r := range rules {
		if r.Pattern == "RI-2" { // the site's adapter calls its peer
			edges["site:"+r.Site] = append(edges["site:"+r.Site], "site:"+r.Peer)
		}
	}
	label := func(node string) string { // site:<site> is the adapter's method
		if site, ok := strings.CutPrefix(node, "site:"); ok {
			return routes[site] + "." + site
		}
		return node
	}
	reachedBy := map[string][]string{} // node -> entry APIs reaching it
	for _, start := range starts {
		seen := map[string]bool{start: true}
		queue := []string{start}
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			reachedBy[n] = append(reachedBy[n], label(start))
			for _, m := range edges[n] {
				if !seen[m] {
					seen[m] = true
					queue = append(queue, m)
				}
			}
		}
	}

	describe := func(site string) (faultSite, error) {
		op, ok := ops[site]
		if !ok {
			return faultSite{}, fmt.Errorf("fault site %q is not a realized storage site", site)
		}
		adapter := routes[site]
		file := filepath.Join(workflowDir, adapter+".go")
		line, _, err := methodLines(file, site, "", "")
		if err != nil {
			return faultSite{}, err
		}
		return faultSite{
			Site: site, Service: owner[site], Callers: sortedCopy(callers[site]), Adapter: adapter,
			Store: op.Store, Collection: op.Collection, Operation: op.Operation,
			File: file, Line: line, Entrypoints: sortedCopy(reachedBy["site:"+site]),
		}, nil
	}

	faults := []fault{}
	pairs := map[[2]string]string{}
	for i, r := range rules {
		f := fault{ID: fmt.Sprintf("F%04d", i+1), Pattern: r.Pattern, Rule: r}
		var err error
		if f.Site, err = describe(r.Site); err != nil {
			return err
		}
		if f.Peer, err = describe(r.Peer); err != nil {
			return err
		}
		pair := [2]string{f.Site.Store + "." + f.Site.Collection, f.Peer.Store + "." + f.Peer.Collection}
		key := pair // in either direction, so each warning involves at most one fault
		slices.Sort(key[:])
		if other, ok := pairs[key]; ok {
			return fmt.Errorf("%s and %s share the collections %s and %s; every fault needs its own pair", other, f.ID, key[0], key[1])
		}
		pairs[key] = f.ID
		if _, f.PeerCallLine, err = methodLines(f.Site.File, r.Site, routes[r.Peer], r.Peer); err != nil {
			return err
		}
		if r.Pattern == "RI-2" {
			p := &prerequisite{Description: "a delete on " + pair[1] + " is reachable from an entry point", Sites: []string{}}
			for site, op := range ops {
				if op.Store == f.Peer.Store && op.Collection == f.Peer.Collection && op.Operation == "delete" && len(reachedBy["site:"+site]) > 0 {
					p.Sites = append(p.Sites, site)
				}
			}
			slices.Sort(p.Sites)
			p.Holds = len(p.Sites) > 0
			f.Prerequisite = p
		}
		faults = append(faults, f)
	}

	out, err := json.MarshalIndent(struct {
		Faults []fault `json:"faults"`
	}{faults}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*faults_file_ptr), 0755); err != nil {
		return err
	}
	return os.WriteFile(*faults_file_ptr, append(out, '\n'), 0644)
}

// resolvedOperation applies the storage choices' operation, in the order
// storage.Resolve does: default, then store, then site.
func resolvedOperation(op topology.StorageOperation, site string, setup *storageSetup) topology.StorageOperation {
	for _, choice := range []string{setup.options.Default.Operation, setup.options.Stores[op.Store].Operation, setup.options.Sites[site].Operation} {
		if choice != "" {
			op.Operation = choice
		}
	}
	return op
}

// methodLines finds the method named site in file, and in it a call
// handler.<peerAdapter>.<peer>(...). Missing ones give line 0.
func methodLines(file, site, peerAdapter, peer string) (method, call int, err error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
	if err != nil {
		return 0, 0, err
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != site {
			continue
		}
		method = fset.Position(fn.Pos()).Line
		if peer == "" {
			return method, 0, nil
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || call != 0 {
				return call == 0
			}
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == peer {
				if recv, ok := sel.X.(*ast.SelectorExpr); ok && recv.Sel.Name == peerAdapter {
					call = fset.Position(c.Pos()).Line
				}
			}
			return true
		})
		return method, call, nil
	}
	return 0, 0, nil
}

func sortedCopy(s []string) []string {
	out := slices.Clone(s)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
