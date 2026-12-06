package opentelemetry

import "testing"

func TestStorageSitesInWorkflow(t *testing.T) {
	for _, sanitized := range []bool{false, true} {
		label := "tagged"
		if sanitized {
			label = "sanitized"
		}
		t.Run(label, func(t *testing.T) {
			traces, err := ParseTraceFile("testdata/storage/dummy.json")
			if err != nil {
				t.Fatal(err)
			}
			if sanitized {
				for i := range traces.Traces {
					for j := range traces.Traces[i].Spans {
						span := &traces.Traces[i].Spans[j]
						op, ok := storageOperation(*span, "owner")
						if !ok {
							continue
						}
						kind := "DB"
						if op.System == "cache" {
							kind = "MC"
						}
						span.OperationName = ""
						span.Tags = []Tag{
							{Key: "span.kind", Value: "client"},
							{Key: "rpctype", Value: kind},
							{Key: "dm", Value: op.Store},
						}
					}
				}
			}

			generator := NewTopologyGenerator()
			if err := generator.ParseTraceFile(traces); err != nil {
				t.Fatal(err)
			}
			topo, err := generator.GenerateTopology()
			if err != nil {
				t.Fatal(err)
			}

			siteCallers := make(map[string]string)
			siteCount := 0
			for _, service := range topo.Services {
				for _, api := range service.APIs {
					for _, call := range api.Outcalls {
						siteCallers[call.APIName] = api.Name
					}
				}
			}
			for _, service := range topo.Services {
				for _, api := range service.APIs {
					op := api.Storage
					if op == nil {
						continue
					}
					siteCount++
					if op.Site != api.Name || siteCallers[api.Name] != op.CallerAPI {
						t.Fatalf("storage site %q was not linked to caller %q", api.Name, op.CallerAPI)
					}
					if (op.Operation == "unknown") != sanitized {
						t.Fatalf("unexpected operation %q for %s trace", op.Operation, label)
					}
				}
			}
			// The sanitized catalog insert and cache write remain distinct, even
			// though both have an empty operation name and the same caller.
			if siteCount != 5 {
				t.Errorf("found %d storage sites, want 5", siteCount)
			}
		})
	}
}
