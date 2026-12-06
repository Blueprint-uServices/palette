package aletheia

import (
	"strings"
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/storage"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func TestPatternOverrides(t *testing.T) {
	dbAPI := func(name, store, operation string) topology.API {
		return topology.API{Name: name, Storage: &topology.StorageOperation{
			Store: store, System: "nosql", Collection: "records", Key: "_id", Operation: operation,
		}}
	}
	mainDelete := dbAPI("DeleteParent", "parents", "delete")
	parentRead := dbAPI("ReadParent", "parents", "read")
	mainWrite := dbAPI("WriteParent", "parents", "write")
	childDelete := dbAPI("DeleteChild", "children", "delete")
	childRead := dbAPI("ReadChild", "children", "read")
	childWrite := dbAPI("WriteChild", "children", "write")
	passthrough := dbAPI("KeepChild", "children", "write")
	topo := &topology.Topology{Services: []topology.Service{{APIs: []topology.API{
		mainDelete, parentRead, mainWrite, childDelete, childRead, childWrite, passthrough,
	}}}}
	base := storage.Options{Default: storage.Choice{Backend: "mongodb"}}
	baseline, err := storage.Resolve(topo, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		rule      Rule
		fragments []string
	}{
		{Rule{Pattern: "RI-1", Site: childDelete.Name, Peer: mainDelete.Name}, []string{"return nil, nil"}},
		{Rule{Pattern: "RI-2", Site: childWrite.Name, Peer: parentRead.Name, DelayMS: 25}, []string{".ReadParent(ctx, args)", "args = peerValue", "25 * time.Millisecond", "collection.InsertOne"}},
		{Rule{Pattern: "RI-3", Site: parentRead.Name, Peer: childRead.Name, Node: "catalog_reader"}, []string{".ReadChild(ctx, args)", "args = peerValue", `GetCollection(ctx, "catalog_reader"`}},
		{Rule{Pattern: "EI-1", Site: childRead.Name, Peer: parentRead.Name, Node: "child_reader"}, []string{".ReadParent(ctx, args)", `GetCollection(ctx, "child_reader"`}},
		{Rule{Pattern: "Un-1", Site: childWrite.Name, Peer: mainWrite.Name, Node: "catalog_writer", UniqueField: "Alias", UniqueValue: "same"}, []string{".WriteParent(ctx, args)", "collection.InsertOne"}},
	} {
		t.Run(test.rule.Pattern, func(t *testing.T) {
			options, err := WithViolations(base, []Rule{test.rule})
			if err != nil {
				t.Fatal(err)
			}
			plan, err := storage.Resolve(topo, options)
			if err != nil {
				t.Fatal(err)
			}
			method := plan.Adapters[plan.Routes[test.rule.Site]].Methods[test.rule.Site]
			for _, fragment := range test.fragments {
				if !strings.Contains(method.Body, fragment) {
					t.Errorf("missing %q in generated method:\n%s", fragment, method.Body)
				}
			}
			if test.rule.Pattern == "RI-1" && strings.Contains(method.Body, "DeleteOne") {
				t.Error("selected cascade still deletes a record")
			}
			if test.rule.Pattern == "EI-1" && strings.Contains(method.Body, "args = peerValue") {
				t.Error("split-entity reads must share the original key")
			}
			if test.rule.Pattern == "Un-1" {
				peer := plan.Adapters[plan.Routes[mainWrite.Name]]
				if peer.Node != "catalog_writer" || !strings.Contains(peer.Methods[mainWrite.Name].Body, `Alias: "same"`) {
					t.Errorf("conflicting write was not emitted at selected replica: %+v", peer)
				}
			}
			body := plan.Adapters[plan.Routes[passthrough.Name]].Methods[passthrough.Name].Body
			original := baseline.Adapters[baseline.Routes[passthrough.Name]].Methods[passthrough.Name].Body
			if body != original {
				t.Error("unselected storage site changed")
			}
		})
	}
}
