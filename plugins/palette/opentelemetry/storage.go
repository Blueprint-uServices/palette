package opentelemetry

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

var storageIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// storageOperation keeps calls with a known datastore kind even when their
// operation, backend, or collection was omitted from the source trace.
func storageOperation(span Span, service string) (topology.StorageOperation, bool) {
	tags := make(map[string]string, len(span.Tags))
	for _, tag := range span.Tags {
		tags[tag.Key] = tag.Str()
	}
	system := strings.ToLower(cmp.Or(tags["db.system.name"], tags["db.system"], tags["cache.system"]))
	var kind string
	switch system {
	case "redis", "memcached", "cache":
		kind = "cache"
	case "mongodb", "cassandra", "dynamodb", "couchbase", "elasticsearch", "nosql":
		kind = "nosql"
	case "postgresql", "postgres", "mysql", "mariadb", "mssql", "sqlite", "oracle", "sql":
		kind = "sql"
	default:
		switch strings.ToLower(cmp.Or(tags["rpctype"], tags["rpc_type"], tags["rpc.type"])) {
		case "db":
			system, kind = "database", "database"
		case "mc":
			system, kind = "memcached", "cache"
		default:
			return topology.StorageOperation{}, false
		}
	}
	operation := strings.ToLower(cmp.Or(tags["db.operation.name"], tags["db.operation"], tags["cache.operation"]))
	switch operation {
	case "select", "find", "findone", "get", "hget", "read", "query":
		operation = "read"
	case "insert", "insertone", "put", "set", "hset", "write", "add":
		operation = "write"
	case "update", "updateone", "replaceone":
		operation = "update"
	case "delete", "deleteone", "del", "remove", "unlink":
		operation = "delete"
	default:
		operation = topology.UnknownStorageOperation
	}

	collection := cmp.Or(tags["db.collection.name"], tags["db.sql.table"], tags["mongodb.collection"], tags["cache.namespace"])
	if collection == "" {
		collection = "records"
		if kind == "cache" {
			collection = "entries"
		}
	}
	store := cmp.Or(tags["palette.storage.store"], tags["db.namespace"], tags["db.name"])
	if store == "" {
		if endpoint := tags["dm"]; endpoint != "" {
			digest := sha256.Sum256([]byte(endpoint))
			store = fmt.Sprintf("%s_%x", system, digest[:8])
		} else {
			store = identifier(service) + "_" + system
			if !storageIdentifier.MatchString(store) {
				store = "store_" + store
			}
		}
	}
	key := cmp.Or(tags["palette.storage.key"], "ID")
	// A default binding is scoped to the location. Explicit bindings
	// describe values shared between stores.
	binding := cmp.Or(tags["palette.storage.binding"], store+"__"+collection+"__"+key)
	for _, name := range []string{store, collection, key, binding} {
		if !storageIdentifier.MatchString(name) {
			return topology.StorageOperation{}, false
		}
	}
	op := topology.StorageOperation{
		TraceSite: tags["palette.storage.site"],
		Service:   service, Store: store, System: kind, Collection: collection,
		Operation: operation, Key: key, Binding: binding,
	}
	if fields := tags["palette.storage.fields"]; fields != "" {
		if err := json.Unmarshal([]byte(fields), &op.Fields); err != nil {
			return topology.StorageOperation{}, false
		}
		for field, variable := range op.Fields {
			if !storageIdentifier.MatchString(field) || !storageIdentifier.MatchString(variable) {
				return topology.StorageOperation{}, false
			}
		}
	}
	return op, true
}

func captureStorageSites(stats *TraceStats, spans map[string]Span) {
	stats.Storage = make(map[string]topology.StorageOperation)
	// Associate each storage span with its caller in the collapsed graph.
	parents := make(map[string]string)
	for parent, children := range stats.Graph {
		for _, child := range children {
			parents[child] = parent
		}
	}
	for spanID, parent := range parents {
		if len(stats.Graph[spanID]) != 0 {
			continue
		}
		owner := stats.ProcMap[spans[parent].Process]
		observed := spans[spanID]
		op, ok := storageOperation(observed, owner)
		for !ok {
			parentID, exists := childOfParent(observed)
			if !exists || !spans[parentID].Skipped() {
				break
			}
			observed = spans[parentID]
			op, ok = storageOperation(observed, owner)
		}
		if !ok {
			continue
		}
		op.CallerAPI = stats.APIName(spans[parent])
		encoded, _ := json.Marshal(op)
		digest := sha256.Sum256(append(encoded, observed.OperationName...))
		op.Site = fmt.Sprintf("PaletteStorage_%x", digest[:8])
		stats.Storage[spanID] = op
	}
}
