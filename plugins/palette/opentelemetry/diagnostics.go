package opentelemetry

import (
	"fmt"
	"log"
	"sort"
	"sync"
)

// Names of the situations TraceDiagnostics reports. Each one is a case where the
// trace says something the model cannot represent exactly, so the traces behind
// it are worth reading before deciding what the model should do instead.
const (
	// DiagRepeatedCall is one API calling the same callee more than once within a
	// single invocation. An outcall is modelled as at-most-once, so the generated
	// system makes the call once however many times the trace shows.
	DiagRepeatedCall = "repeated-call"

	// DiagSelfCall is an API calling itself. Generated code recurses on its own
	// method, which is only right if the trace really is recursion rather than a
	// second instance of the same service.
	DiagSelfCall = "self-call"

	// DiagStrandedClient is a client-shaped span with no child: same-service
	// parent, no callee span. Either the callee emits no spans, or the call did
	// not happen on this path. It survives as an API of the caller's own service.
	DiagStrandedClient = "stranded-client"

	// DiagMalformedSpan is a span whose process carries no service name.
	DiagMalformedSpan = "malformed-span"

	// DiagIncompleteTrace is a trace dropped because a stranded client span names
	// an operation seen completing calls elsewhere in the same file.
	DiagIncompleteTrace = "incomplete-trace"

	// DiagLongSpan is a span longer than TraceDiagnostics.LongSpanUs.
	DiagLongSpan = "long-span"
)

// TraceDiagnostics records where in a trace set each of the above occurs, down
// to the file and trace id, so they can be looked at by hand.
//
// Only the first PerScenario of each are logged; the rest are counted and
// reported by Summary. Without that cap a repeated call in a hot operation
// would produce a line per trace and bury everything else.
type TraceDiagnostics struct {
	// PerScenario caps how many examples of each situation are logged. Zero
	// means the default of 20.
	PerScenario int

	// LongSpanUs is the duration above which a span is reported, in
	// microseconds. Zero disables the check.
	LongSpanUs uint64

	mu     sync.Mutex
	logged map[string]int
	total  map[string]int
}

func NewTraceDiagnostics() *TraceDiagnostics {
	return &TraceDiagnostics{
		PerScenario: 20,
		logged:      make(map[string]int),
		total:       make(map[string]int),
	}
}

// report notes one occurrence, logging it if the scenario has not already hit
// its cap. detail is whatever identifies the case inside the trace.
func (d *TraceDiagnostics) report(scenario string, file string, traceID string, detail string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	d.total[scenario]++
	cap := d.PerScenario
	if cap == 0 {
		cap = 20
	}
	if d.logged[scenario] >= cap {
		return
	}
	d.logged[scenario]++
	log.Printf("[%s] %s trace=%s %s", scenario, file, traceID, detail)
	if d.logged[scenario] == cap {
		log.Printf("[%s] further occurrences will be counted but not logged; raise PerScenario to see more", scenario)
	}
}

// Summary logs how many times each situation occurred across the whole run.
func (d *TraceDiagnostics) Summary() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.total) == 0 {
		log.Println("trace diagnostics: nothing to report")
		return
	}
	scenarios := make([]string, 0, len(d.total))
	for s := range d.total {
		scenarios = append(scenarios, s)
	}
	sort.Strings(scenarios)

	log.Println("trace diagnostics:")
	for _, s := range scenarios {
		log.Printf("  %-18s %d occurrences (%d logged)", s, d.total[s], d.logged[s])
	}
}

// diagnose reports everything notable about one trace. Called after the trace
// has been analysed, so span roles are decided and the graph is resolved.
func (tg *TopologyGenerator) diagnose(file string, t *Trace, analysis traceAnalysis) {
	d := tg.Diagnostics
	if d == nil {
		return
	}

	spans := make(map[string]*Span, len(t.Spans))
	for i := range t.Spans {
		spans[t.Spans[i].SpanID] = &t.Spans[i]
	}

	// A name that says which API this is, in the form the topology will use.
	name := func(s *Span) string {
		return apiName(analysis.ProcMap[s.Process], s.OperationName, tg.QualifyAPINames)
	}

	for i := range t.Spans {
		s := &t.Spans[i]
		switch s.Role {
		case RoleMalformed:
			d.report(DiagMalformedSpan, file, t.TraceID,
				fmt.Sprintf("span=%s op=%q process=%q has no service name", s.SpanID, s.OperationName, s.Process))
		case RoleStrandedClient:
			d.report(DiagStrandedClient, file, t.TraceID,
				fmt.Sprintf("span=%s %s has a same-service parent but no callee span", s.SpanID, name(s)))
		}
		if d.LongSpanUs > 0 && s.Duration > d.LongSpanUs {
			d.report(DiagLongSpan, file, t.TraceID,
				fmt.Sprintf("span=%s %s duration=%dus", s.SpanID, name(s), s.Duration))
		}
	}

	// Repeated and self calls are properties of one caller's children, so they
	// are read off the resolved graph rather than the raw parent links.
	for parentID, children := range analysis.Graph {
		parent, ok := spans[parentID]
		if !ok || len(children) < 1 {
			continue
		}
		counts := make(map[string]int, len(children))
		for _, childID := range children {
			child, ok := spans[childID]
			if !ok {
				continue
			}
			counts[name(child)]++
		}
		for callee, n := range counts {
			if n > 1 {
				d.report(DiagRepeatedCall, file, t.TraceID,
					fmt.Sprintf("span=%s %s calls %s %d times in one invocation", parentID, name(parent), callee, n))
			}
			if callee == name(parent) {
				d.report(DiagSelfCall, file, t.TraceID,
					fmt.Sprintf("span=%s %s calls itself", parentID, name(parent)))
			}
		}
	}
}

// diagnoseIncomplete reports a trace dropped as incomplete, naming the span that
// triggered it so the call it claims is missing can be looked for.
func (tg *TopologyGenerator) diagnoseIncomplete(file string, t *Trace, analysis traceAnalysis, rpcOps map[string]bool) {
	d := tg.Diagnostics
	if d == nil {
		return
	}
	for i := range t.Spans {
		s := &t.Spans[i]
		if s.Role != RoleStrandedClient || !rpcOps[spanOpKey(*t, *s)] {
			continue
		}
		d.report(DiagIncompleteTrace, file, t.TraceID,
			fmt.Sprintf("span=%s %s is childless here but completes calls elsewhere in this file",
				s.SpanID, apiName(analysis.ProcMap[s.Process], s.OperationName, tg.QualifyAPINames)))
		return
	}
}
