# Implementing a Palette storage realizer

A storage realizer turns a traced database or cache call into a method on a
generated Blueprint workflow adapter. It defines the backend interface, how
to wire the backend, and the Go code for each operation. The workflow
generator still decides when to call the method. Wiring specs register
realizers by name and can select them across the topology, for a logical
store, or for a single call site. [Realizer and resolver source](../plugins/palette/storage/storage.go) · [Generated storage code examples](generated-storage-code.md)

## Realizer contract

`storage.Realizer` is a Go struct containing callbacks.

| Field | When required | Contract |
| --- | --- | --- |
| `Interface string` | Always | Name of an interface in Blueprint's `runtime/core/backend` package, such as `Cache`, `NoSQLDatabase`, or `RelationalDB`. Supply the bare name. Palette generates a constructor parameter and a handler field of that type. |
| `Generate func(topology.StorageOperation) (storage.Method, error)` | Always | Produce the Go method body and imports for one resolved call. Return an error for a backend, operation, or schema the realizer cannot handle. |
| `Bind func(wiring.WiringSpec, string) string` | When the choice has no `Node` | Declare a compatible backend under the supplied name and return that name. A Blueprint container function such as `redis.Container` can serve as the callback. With an explicit `Node`, the wiring spec supplies the backend and Palette skips `Bind`. |
| `Modules map[string]string` | When emitted code needs extra Go modules | Map module paths to versions. Palette adds these requirements to the generated workflow's `go.mod` and rejects conflicting version declarations across adapters. |
| `Setup func([]topology.StorageOperation) ([]string, error)` | Optional | Generate ordered Go statements for the adapter constructor. Palette calls this once per adapter during generation with all the operations assigned to it. The emitted statements run when the adapter is constructed. Use `ctx` and the typed backend parameter `store`. |

`Generate` receives the selected verb in `op.Operation` and the actual Blueprint
backend node name in `op.Store`. It also receives the call-site ID in `op.Site`
and the observed collection, key, and field metadata. The store selector in
the wiring options uses the logical trace store name. In generated calls such
as MongoDB's `GetCollection`, use the resolved backend name from `op.Store`.

Return a `storage.Method` with these fields.

- `Body` contains the statements inside a method with signature
  `(ctx context.Context, args []byte) ([]byte, error)`. Use `handler.backend`
  for the typed backend client.
- `Imports` lists the package paths used by the body. The adapter supplies
  `context` and Blueprint's `backend` package. Include imports needed by
  constructor setup in the adapter's method import lists as well.

Palette checks that the interface name is a valid Go identifier and that
the required callbacks are present. The generated Go build checks that the
interface exists and that the method bodies type-check. Use Blueprint's
`gogen.ExecuteTemplate` for generated fragments, following the built-in
realizers. [Native realizers](../plugins/palette/storage/native.go) · [Operation templates](../plugins/palette/storage/templates.go) · [Adapter generation](../plugins/palette/storage_realization.go)

## Register and select a realizer

Register a realizer in `storage.Options.Realizers` and use the same name in
`Choice.Backend`. Palette applies the default choice first, then any store
choice, then any site choice. A site choice is keyed by the storage API's
name in the topology. Set `Choice.Operation` to override the observed verb,
for example when the trace records `unknown`.

This wiring helper registers a read-only Redis realizer and selects it for one
site. Pass the returned specification to a Palette `Create*Workflow` function.

```go
package specs

import (
	"fmt"

	"github.com/blueprint-uservices/blueprint/blueprint/pkg/wiring"
	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/blueprint/plugins/redis"
	"github.com/blueprint-uservices/palette/plugins/palette"
	"github.com/blueprint-uservices/palette/plugins/palette/storage"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func withRedisRead(spec wiring.WiringSpec, site string) wiring.WiringSpec {
	return palette.WithStorageRealizations(spec, storage.Options{
		Realizers: map[string]storage.Realizer{
			"redis-read": {
				Interface: "Cache",
				Bind:      redis.Container,
				Generate:  generateRedisRead,
			},
		},
		Sites: map[string]storage.Choice{
			site: {Backend: "redis-read", Operation: "read"},
		},
	})
}

func generateRedisRead(op topology.StorageOperation) (storage.Method, error) {
	if op.System != "cache" || op.Operation != "read" {
		return storage.Method{}, fmt.Errorf("expected a cache read, got %s %s", op.System, op.Operation)
	}
	body, err := gogen.ExecuteTemplate("RedisRead", redisReadTemplate, op)
	if err != nil {
		return storage.Method{}, err
	}
	return storage.Method{Body: body}, nil
}

const redisReadTemplate = `var value []byte
key := {{printf "%q" .Collection}} + ":" + string(args)
_, err := handler.backend.Get(ctx, key, &value)
return value, err`
```

To reuse a Redis node that the wiring spec already declared, set
`Node: "my_cache"` in the choice. Sites with the same realizer and backend node
share an adapter. For automatically bound backends, Palette groups sites by
logical store and realizer.

## Replace the method at a selected site

Use `storage.SiteOverride` in `Options.Overrides` to change one method while
keeping its resolved backend and constructor setup. Palette calls the
realizer's `Generate` first, so the underlying choice must support the site.
It then calls the override's required `Generate` callback with a
`storage.SiteMethod`. This supplies the resolved operation, backend interface
name, and original `Method` in `Native`. The callback returns the replacement
`Method`. Preserve its imports if the replacement uses the original body.

An override can name a peer storage site to inspect its resolved operation.
Set `CallsPeer` when the generated method calls that peer. Palette then wires
the peer adapter as a dependency when needed. Use the supplied
`PeerReceiver` and `Peer.Site` to render the call. Both sites must resolve to
native backends. Palette rejects call cycles and adapter dependency cycles.
Aletheia uses this hook for its per-site integrity patterns.
[Aletheia configuration](aletheia.md#select-integrity-violations) · [Override examples](../plugins/aletheia/realizers.go)
