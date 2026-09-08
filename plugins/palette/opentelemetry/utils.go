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

func spanRole(s Span, children []string) SpanRole {
	if s.Kind() == "client" {
		if len(children) == 1 {
			return RoleClient
		} else if len(children) == 0 {
			return RoleStrandedClient
		}
	}

	return RoleWork
}

// analyzeTrace classifies every span in a trace, marks the client halves, and measures what each caller observed
func analyzeTrace(t *Trace, overheadUs uint64) traceAnalysis {
	procMap := make(map[string]string, len(t.Processes))
	for pname, proc := range t.Processes {
		procMap[pname] = sanitizeServiceName(proc.ServiceName)
	}

	durOf := make(map[string]uint64, len(t.Spans))
	call_latency := make(map[string]uint64, len(t.Spans))
	for _, s := range t.Spans {
		durOf[s.SpanID] = s.Duration
		call_latency[s.SpanID] = s.Duration + overheadUs
	}
	overhead := make(map[string]uint64)

	children := buildGraph(t.Spans)

	for i := range t.Spans {
		s := &t.Spans[i]
		s.Role = spanRole(*s, children[s.SpanID])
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

// networkCallOps collects operation names seen acting as the client half of a remote call anywhere in a file
func networkCallOps(traces []Trace) map[string]bool {
	ops := make(map[string]bool)
	for _, t := range traces {
		for _, s := range t.Spans {
			if s.Role == RoleClient {
				ops[s.OperationName] = true
			}
		}
	}
	return ops
}

// markIncompleteTraces marks every trace in a file that is missing a span it should contain, and returns how many it marked
func markIncompleteTraces(traces []Trace, networkCallOps map[string]bool) int {
	marked := 0
	for i := range traces {
		if incompleteTrace(traces[i], networkCallOps) {
			traces[i].Skipped = true
			marked++
		}
	}
	return marked
}

// incompleteTrace reports whether a trace is missing a span it should contain
func incompleteTrace(t Trace, networkCallOps map[string]bool) bool {
	for _, s := range t.Spans {
		if s.Role == RoleStrandedClient && networkCallOps[s.OperationName] {
			return true
		}
	}
	return false
}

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
	s := strings.ReplaceAll(opname, "/", "")
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, " ", "_")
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
