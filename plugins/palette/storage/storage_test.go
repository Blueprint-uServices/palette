package storage

import (
	"strings"
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func TestResolveStorageSiteOverrides(t *testing.T) {
	topo := &topology.Topology{Services: []topology.Service{{APIs: []topology.API{
		{Name: "CacheGet", Storage: &topology.StorageOperation{Store: "cache", Collection: "pages", System: "cache", Operation: "read"}},
		{Name: "CacheUnknown", Storage: &topology.StorageOperation{Store: "cache", Collection: "pages", System: "cache", Operation: topology.UnknownStorageOperation}},
		{Name: "OtherCache", Storage: &topology.StorageOperation{Store: "other", Collection: "pages", System: "cache", Operation: "write"}},
	}}}}
	options := Options{
		Default: Choice{Backend: "simulate"},
		Stores:  map[string]Choice{"cache": {Backend: "redis", Node: "shared_cache"}},
		Sites:   map[string]Choice{"CacheUnknown": {Operation: "Put"}},
	}
	plan, err := Resolve(topo, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Adapters) != 1 || len(plan.Routes) != 2 || plan.Routes["CacheGet"] != plan.Routes["CacheUnknown"] {
		t.Fatalf("expected two native calls sharing one backend, got %+v", plan)
	}
	adapter := plan.Adapters[plan.Routes["CacheGet"]]
	if adapter.Node != "shared_cache" || adapter.AutoBind ||
		!strings.Contains(adapter.Methods["CacheGet"].Body, "backend.Get(") ||
		!strings.Contains(adapter.Methods["CacheUnknown"].Body, "backend.Put(") {
		t.Fatalf("unexpected adapter: %+v", adapter)
	}
	if topo.Services[0].APIs[1].Storage.Operation != topology.UnknownStorageOperation {
		t.Fatal("resolving a choice modified the learned operation")
	}
	delete(options.Sites, "CacheUnknown")
	if _, err := Resolve(topo, options); err == nil || !strings.Contains(err.Error(), "CacheUnknown") {
		t.Fatalf("expected a site-specific error for an unknown operation, got %v", err)
	}
}

func TestResolveMongoUsesWiredDatabaseName(t *testing.T) {
	topo := &topology.Topology{Services: []topology.Service{{APIs: []topology.API{
		{Name: "Find", Storage: &topology.StorageOperation{
			Store: "observed", System: "nosql", Collection: "items", Key: "_id", Operation: "read",
		}},
	}}}}
	plan, err := Resolve(topo, Options{Default: Choice{Backend: "mongodb", Node: "wired_db"}})
	if err != nil {
		t.Fatal(err)
	}
	method := plan.Adapters[plan.Routes["Find"]].Methods["Find"]
	if !strings.Contains(method.Body, `GetCollection(ctx, "wired_db", "items")`) {
		t.Fatalf("expected the wired database name, got %s", method.Body)
	}
}
