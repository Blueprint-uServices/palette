package opentelemetry

import "strings"

func buildGraph(spans []Span) map[string][]string {
	g := make(map[string][]string)
	for _, s := range spans {
		if _, ok := g[s.SpanID]; !ok {
			g[s.SpanID] = []string{}
		}
		for _, ref := range s.References {
			if ref.RefType == CHILD_TYPE {
				if v, ok := g[ref.SpanID]; !ok {
					g[ref.SpanID] = []string{s.SpanID}
				} else {
					g[ref.SpanID] = append(v, s.SpanID)
				}
			}
		}
	}
	return g
}

// childOfParent returns a span's CHILD_OF parent id, if it has one.
func childOfParent(s Span) (string, bool) {
	for _, ref := range s.References {
		if ref.RefType == CHILD_TYPE {
			return ref.SpanID, true
		}
	}
	return "", false
}

// collapseClientServerSpans removes the client half of each RPC, keeping the
// server span, and re-parents the server onto the client's parent.
//
// A distributed trace records one RPC as two spans that share an operation
// name: a client span in the caller and a server span in the callee. Left in
// place, the caller gains an "API" whose sanitized name collides with the
// callee's; the GCM link names then collapse onto that shared name and form a
// self-loop, which the causal fitter rejects as a cycle. Apollo never hit this
// because its services are instrumented without client spans - real traces such
// as HotelReservation's are not.
//
// A client span is identified structurally, since span kinds are not parsed: a
// span whose child carries the same sanitized operation name. The client is
// always the parent (the caller initiates), so the parent is dropped and the
// child kept.
//
// The second return value maps each surviving span id to the duration its
// caller observed for it. The two halves of an RPC measure different things:
// the server span is the work the callee did, while the client span is how long
// the caller waited, which additionally covers serialization and the network.
// Both are needed - a callee's own model should reproduce its work, but a
// caller's latency depends on the wait - so the client span's duration is
// carried out here rather than being discarded with the span. Spans with no
// client half (a datastore call, say) report their own duration, which is
// already what the caller waited for.
func collapseClientServerSpans(spans []Span, procMap map[string]string) ([]Span, map[string]uint64) {
	copied := make([]Span, len(spans))
	copy(copied, spans)

	index := make(map[string]int, len(copied))
	for i := range copied {
		index[copied[i].SpanID] = i
	}

	children := make(map[string][]string)
	for _, s := range copied {
		if parent, ok := childOfParent(s); ok {
			children[parent] = append(children[parent], s.SpanID)
		}
	}

	// call_latency defaults to each span's own duration, which is already the
	// caller-observed time for anything that has no separate client span.
	call_latency := make(map[string]uint64, len(copied))
	for _, s := range copied {
		call_latency[s.SpanID] = s.Duration
	}

	removed := make(map[string]bool)
	for _, s := range copied {
		op := sanitizeOpName(s.OperationName)
		for _, childID := range children[s.SpanID] {
			childIdx, ok := index[childID]
			if !ok {
				continue
			}
			if sanitizeOpName(copied[childIdx].OperationName) == op {
				removed[s.SpanID] = true
				// Hand the client's measurement to the server span that
				// replaces it, before this one is dropped.
				call_latency[childID] = s.Duration
				break
			}
		}
	}

	if len(removed) == 0 {
		return copied, call_latency
	}

	// Resolve a parent id to the nearest ancestor that survives, so a chain of
	// stacked client spans collapses onto a single point. Uses the original,
	// un-rewritten references.
	resolve := func(id string) (string, bool) {
		for removed[id] {
			idx, ok := index[id]
			if !ok {
				return "", false
			}
			parent, ok := childOfParent(copied[idx])
			if !ok {
				return "", false
			}
			id = parent
		}
		return id, true
	}

	result := make([]Span, 0, len(copied)-len(removed))
	for _, s := range copied {
		if removed[s.SpanID] {
			continue
		}
		new_refs := make([]Reference, 0, len(s.References))
		for _, ref := range s.References {
			if ref.RefType != CHILD_TYPE {
				new_refs = append(new_refs, ref)
				continue
			}
			// Re-anchor to the nearest surviving ancestor; if every ancestor
			// up to the root was a client span, drop the reference so this span
			// becomes a root.
			if parent, ok := resolve(ref.SpanID); ok {
				ref.SpanID = parent
				new_refs = append(new_refs, ref)
			}
		}
		s.References = new_refs
		result = append(result, s)
	}
	return result, call_latency
}

// sanitizeOpName turns a raw span operation name into an API name/id. That
// name is later used verbatim as a Go method name (in every codegen mode) and
// as a lookup key shared between topology.json and causal_info.json, so it
// must come out as a valid Go identifier fragment. gRPC operation names such
// as "/user.User/CheckUser" contain both "/" and "." - "/" is dropped, but a
// literal "." previously survived and produced generated methods like
// "Search.SearchNearby", which is not valid Go syntax.
func sanitizeOpName(opname string) string {
	s := strings.ReplaceAll(opname, "/", "")
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, ".", "_")

	if s == "" {
		s = "Base"
	}
	return s
}

func sanitizeServiceName(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}
