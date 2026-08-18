package opentelemetry

import (
	"strings"
	"unicode"
)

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

// isClientSpan reports whether s is the client half of a remote call: the span
// the caller records while it waits, as opposed to the server span the callee
// records while it works.
//
// The halves are told apart by position in the tree rather than by a span.kind
// tag, because not every exporter emits one. A client span's position is
// distinctive - the service boundary passes below it, not above it:
//
//	frontend  SearchHandler             <- the caller's own work
//	frontend    SearchClient_Nearby     <- same service as its parent ...
//	search        SearchServer_Nearby   <- ... and its child is not
//
// All four conditions have to hold:
//
//  1. It has a CHILD_OF parent. Condition 2 compares this span's service
//     against its parent's, so with no parent there is nothing to compare.
//  2. That parent is in the same service, which is what makes it a stub running
//     inside the caller's own process rather than work done elsewhere.
//  3. It has at least one child, the server span on the far side of the wire.
//  4. Every child is in another service. A single same-service child means the
//     span does local work too, making it an ordinary span that calls out.
//
// Condition 3 is what protects an uninstrumented backend. A call whose server
// emits no span appears as a childless client span, and that
// span is the only record of the work; dropping it would delete the work rather
// than re-attribute it, so it is left alone and counted as the callee's own.
func isClientSpan(s Span, kids []string, svcOf map[string]string) bool {
	service := svcOf[s.SpanID]

	parentID, ok := childOfParent(s)
	if !ok {
		return false
	}
	if parentSvc, ok := svcOf[parentID]; !ok || parentSvc != service {
		return false
	}
	if len(kids) == 0 {
		return false
	}
	// Unlike the parent above, a child id always resolves: buildGraph only ever
	// lists ids of spans it was given.
	for _, childID := range kids {
		if svcOf[childID] == service {
			return false
		}
	}
	return true
}

// resolveCallLatencies determines, for every span, how long its caller waited for
// it, and removes the client half of each RPC.
//
// A remote call is timed twice: the callee records how long it worked (the server
// span), and the caller records how long it waited (the client span). The two
// differ by the network and serialization cost. Palette's Generated code always measures the
// caller's side, it puts a stopwatch around the outgoing call, so a caller's
// model has to be fitted against the caller-observed duration. See
// isClientSpan for how the two halves are told apart.
//
// The second return value maps each surviving span id to its caller-observed
// duration. Where no client span exists the span's own
// duration is used, plus overheadUs if the caller supplied an estimate.
func resolveCallLatencies(spans []Span, procMap map[string]string, overheadUs uint64) ([]Span, map[string]uint64) {
	// Parent links are captured before anything is rewritten, so resolve below
	// walks the tree as the trace originally described it.
	parentOf := make(map[string]string, len(spans))
	for _, s := range spans {
		if parent, ok := childOfParent(s); ok {
			parentOf[s.SpanID] = parent
		}
	}
	children := buildGraph(spans)

	// Absent a client span there is nothing measured to use, so fall back to the
	// span's own duration plus whatever overhead the caller configured. A measured
	// client duration overwrites this below and already includes the real cost.
	call_latency := make(map[string]uint64, len(spans))
	for _, s := range spans {
		call_latency[s.SpanID] = s.Duration + overheadUs
	}

	svcOf := make(map[string]string, len(spans))
	for _, s := range spans {
		svcOf[s.SpanID] = procMap[s.Process]
	}

	removed := make(map[string]bool)
	for _, s := range spans {
		kids := children[s.SpanID]
		if !isClientSpan(s, kids, svcOf) {
			continue
		}
		removed[s.SpanID] = true
		// Hand the caller's measurement to the span that replaces this one. A
		// client span wraps a single remote call, so kids holds one id; several
		// would each be credited the whole wait.
		for _, childID := range kids {
			call_latency[childID] = s.Duration
		}
	}

	if len(removed) == 0 {
		return spans, call_latency
	}

	// Resolve a parent id to the span that replaced it
	resolve := func(id string) (string, bool) {
		for removed[id] {
			parent, ok := parentOf[id]
			if !ok {
				return "", false
			}
			id = parent
		}
		return id, true
	}

	result := make([]Span, 0, len(spans)-len(removed))
	for _, s := range spans {
		if removed[s.SpanID] {
			// Keep the map's keys in step with the spans actually returned.
			delete(call_latency, s.SpanID)
			continue
		}
		new_refs := make([]Reference, 0, len(s.References))
		for _, ref := range s.References {
			if ref.RefType != CHILD_TYPE {
				new_refs = append(new_refs, ref)
				continue
			}
			// Re-anchor to the nearest surviving ancestor; if every ancestor up
			// to the root was a client span, drop the reference so this span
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

func sanitizeOpName(opname string) string {
	s := strings.ReplaceAll(opname, "/", "")
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, " ", "_")

	if s == "" {
		s = "Base"
	}

	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func sanitizeServiceName(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}
