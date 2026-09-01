package opentelemetry

import (
	"strings"
	"unicode"
)

// getImmediateAncestor walks up from id through skipped spans and returns the first kept ancestor.
// Returns false if the walk runs off the top of the trace
func getImmediateAncestor(id string, parentOf map[string]string, skipped map[string]bool) (string, bool) {
	for skipped[id] {
		next, ok := parentOf[id]
		if !ok {
			return "", false
		}
		id = next
	}
	return id, true
}

func buildGraph(spans []Span) map[string][]string {
	parentOf := make(map[string]string, len(spans))
	skipped := make(map[string]bool)
	for _, s := range spans {
		if parent, ok := childOfParent(s); ok {
			parentOf[s.SpanID] = parent
		}
		if s.Skipped() {
			skipped[s.SpanID] = true
		}
	}

	g := make(map[string][]string)
	for _, s := range spans {
		if s.Skipped() {
			continue
		}
		if _, ok := g[s.SpanID]; !ok {
			g[s.SpanID] = []string{}
		}
		for _, ref := range s.References {
			if ref.RefType != CHILD_TYPE {
				continue
			}
			parent, ok := getImmediateAncestor(ref.SpanID, parentOf, skipped)
			if !ok {
				continue
			}
			if v, ok := g[parent]; !ok {
				g[parent] = []string{s.SpanID}
			} else {
				g[parent] = append(v, s.SpanID)
			}
		}
	}
	return g
}

// childOfParent returns a span's parent id from CHILD_OF reference
func childOfParent(s Span) (string, bool) {
	for _, ref := range s.References {
		if ref.RefType == CHILD_TYPE {
			return ref.SpanID, true
		}
	}
	return "", false
}

// spanRole classifies s by the part it plays in a remote call.
//
// detectClients selects whether the client half of a remote call is identified
// at all. It can only be identified structurally - a span nested under a
// same-service parent - which assumes the only reason for such nesting is a
// client stub. That holds where a trace records nothing but RPC boundaries. A
// system that instruments its own internal operations breaks it: an ordinary
// nested function then looks exactly like a stub, and collapsing it deletes a
// real API and moves its work into the caller.
//
// With detection off, no span is a client half and none is stranded: nesting is
// simply nesting, a same-service child becomes a local call, and call latency
// falls back to the callee's own duration.
func spanRole(s Span, kids []string, svcOf map[string]string, detectClients bool) SpanRole {
	service := svcOf[s.SpanID]

	// A span whose process carries no service name cannot be attributed to
	// anything. Left in, it becomes an API of a service with no name, which is
	// not a service any generated code can hold.
	if service == "" {
		return RoleMalformed
	}

	if !detectClients {
		return RoleWork
	}

	// the span has a parent in CHILD_OF reference
	parentID, ok := childOfParent(s)
	if !ok {
		return RoleWork
	}

	// the parent span belongs to the same service as the span
	if parentSvc, ok := svcOf[parentID]; !ok || parentSvc != service {
		return RoleWork
	}

	// a client span can potentially have no children if the callee emits no spans.
	// it can also potentially have multiple children (e.g. retries).
	// in both cases, we let the client span survive into the topology as work done inside the caller's process.
	if len(kids) == 0 {
		return RoleStrandedClient
	}
	if len(kids) > 1 {
		return RoleWork
	}

	// the span has a child span belonging to another service, signifying a remote call pattern
	if svcOf[kids[0]] != service {
		return RoleClient
	}
	return RoleWork
}

type traceAnalysis struct {
	// ProcMap maps a process id to the service that runs it
	ProcMap map[string]string
	// Graph maps each span to its children
	Graph map[string][]string
	// CallLatency maps a span to how long its caller waited for it
	CallLatency map[string]uint64
	// Overhead maps how much longer a caller span waited for than the span itself took
	Overhead map[string]uint64
}

// analyzeTrace classifies every span in a trace, marks the client halves, and measures what each caller observed
func analyzeTrace(t *Trace, overheadUs uint64, detectClients bool) traceAnalysis {
	procMap := make(map[string]string, len(t.Processes))
	for pname, proc := range t.Processes {
		procMap[pname] = sanitizeServiceName(proc.ServiceName)
	}

	svcOf := make(map[string]string, len(t.Spans))
	durOf := make(map[string]uint64, len(t.Spans))
	call_latency := make(map[string]uint64, len(t.Spans))
	for _, s := range t.Spans {
		svcOf[s.SpanID] = procMap[s.Process]
		durOf[s.SpanID] = s.Duration
		call_latency[s.SpanID] = s.Duration + overheadUs
	}
	overhead := make(map[string]uint64)

	children := buildGraph(t.Spans)

	for i := range t.Spans {
		s := &t.Spans[i]
		s.Role = spanRole(*s, children[s.SpanID], svcOf, detectClients)
		if s.Role != RoleClient {
			continue
		}

		callee := children[s.SpanID][0]
		call_latency[callee] = s.Duration

		if s.Duration > durOf[callee] {
			overhead[callee] = s.Duration - durOf[callee]
		} else {
			overhead[callee] = 0
		}
	}

	return traceAnalysis{
		ProcMap:     procMap,
		Graph:       buildGraph(t.Spans),
		CallLatency: call_latency,
		Overhead:    overhead,
	}
}

func spanOpKey(t Trace, s Span) string {
	return sanitizeServiceName(t.Processes[s.Process].ServiceName) + "\x00" + s.OperationName
}

// rpcClientOps collects the operations seen acting as the client half of a remote call anywhere in a file
func rpcClientOps(traces []Trace) map[string]bool {
	ops := make(map[string]bool)
	for _, t := range traces {
		for _, s := range t.Spans {
			if s.Role == RoleClient {
				ops[spanOpKey(t, s)] = true
			}
		}
	}
	return ops
}

// markIncompleteTraces marks every trace in a file that is missing a span it should contain, and returns how many it marked
func markIncompleteTraces(traces []Trace, rpcOps map[string]bool) int {
	marked := 0
	for i := range traces {
		if incompleteTrace(traces[i], rpcOps) {
			traces[i].Skipped = true
			marked++
		}
	}
	return marked
}

// incompleteTrace reports whether a trace is missing a span it should contain
func incompleteTrace(t Trace, rpcOps map[string]bool) bool {
	for _, s := range t.Spans {
		if s.Role == RoleStrandedClient && rpcOps[spanOpKey(t, s)] {
			return true
		}
	}
	return false
}

// sanitizeIdent replaces everything that cannot appear in a Go identifier with
// an underscore. Operation names reach codegen as method names, and real traces
// carry characters that generated code cannot hold: the Uber operations use ::
// heavily, along with -, braces, brackets and a scattering of punctuation.
func sanitizeIdent(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func sanitizeOpName(opname string) string {
	// Dropping / and . rather than replacing them is kept as it was, so names
	// already recorded from other trace sets do not shift.
	s := strings.ReplaceAll(opname, "/", "")
	s = strings.ReplaceAll(s, ".", "")
	s = sanitizeIdent(s)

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
