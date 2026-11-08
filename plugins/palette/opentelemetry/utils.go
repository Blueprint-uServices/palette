package opentelemetry

import (
	"regexp"
	"slices"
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
		if s.Skipped() || s.Dropped {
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

// ancestorAPIs maps every span in the trace's graph to the distinct APIs
// above it, outermost first. A recursive call keeps its first appearance.
// ancestorAPIs gives each span the distinct APIs above it, outermost first, and
// the API of its immediate caller.
func ancestorAPIs(ts TraceStats, spans map[string]Span) (map[string][]string, map[string]string) {
	parent := make(map[string]string)
	for p, cs := range ts.Graph {
		for _, c := range cs {
			parent[c] = p
		}
	}
	out := make(map[string][]string, len(ts.Graph))
	callers := make(map[string]string, len(ts.Graph))
	for id := range ts.Graph {
		if p, ok := parent[id]; ok {
			callers[id] = ts.APIName(spans[p])
		}
		var chain []string
		for p, ok := parent[id]; ok; p, ok = parent[p] {
			chain = append(chain, ts.APIName(spans[p]))
		}
		slices.Reverse(chain)
		seen := map[string]bool{}
		distinct := chain[:0]
		for _, a := range chain {
			if !seen[a] {
				seen[a] = true
				distinct = append(distinct, a)
			}
		}
		out[id] = distinct
	}
	return out, callers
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
func analyzeTrace(t *Trace, overheadUs uint64, skewOverlapUs uint64) TraceStats {
	skew := correctClockSkew(t, skewOverlapUs)

	procMap := make(map[string]string, len(t.Processes))
	for pname, proc := range t.Processes {
		procMap[pname] = sanitizeServiceName(proc.ServiceName)
	}

	durOf := make(map[string]uint64, len(t.Spans))
	call_interval := make(map[string]Interval, len(t.Spans))
	for _, s := range t.Spans {
		durOf[s.SpanID] = s.Duration
		call_interval[s.SpanID] = Interval{Start: s.StartTime, End: s.StartTime + s.Duration}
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
		call_interval[callee] = Interval{Start: s.StartTime, End: s.StartTime + s.Duration}

		if s.Duration > durOf[callee] {
			overhead[callee] = s.Duration - durOf[callee]
		} else {
			overhead[callee] = 0
		}
	}

	return TraceStats{
		ProcMap:                 procMap,
		Graph:                   buildGraph(t.Spans),
		EffectiveSpanIntervals:  call_interval,
		OutcallNetworkOverheads: overhead,
		LocalExecs:              map[string]uint64{},
		Skew:                    skew,
	}
}

var serviceNameRE = regexp.MustCompile(`^unknown_service:(.+?)(?:_service)?_proc(?:ess)?$`)

func apiName(service string, opname string) string {
	if m := serviceNameRE.FindStringSubmatch(service); m != nil {
		service = m[1]
	}
	service = identifier(service)

	op := identifier(strings.NewReplacer("/", "", ".", "").Replace(opname))
	if op == "" {
		op = "Base"
	}

	if strings.HasPrefix(strings.ToLower(op), strings.ToLower(service)) {
		return upperFirst(op)
	}
	return upperFirst(service + "_" + upperFirst(op))
}

// identifier replaces characters that cannot appear in a Go identifier with an underscore.
func identifier(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '_'
	}, s)
}

func upperFirst(s string) string {
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func sanitizeServiceName(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}
