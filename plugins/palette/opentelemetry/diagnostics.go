package opentelemetry

import (
	"fmt"
	"log"
	"sort"
	"strings"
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

	// ClientSpanRows caps how many operations the client-span report lists.
	// Zero means the default of 40.
	ClientSpanRows int

	mu      sync.Mutex
	logged  map[string]int
	total   map[string]int
	clients map[string]*clientSpanStat
}

func NewTraceDiagnostics() *TraceDiagnostics {
	return &TraceDiagnostics{
		PerScenario:    20,
		ClientSpanRows: 40,
		logged:         make(map[string]int),
		total:          make(map[string]int),
		clients:        make(map[string]*clientSpanStat),
	}
}

// maxGapSamples bounds how many duration samples are kept per operation. The
// median only needs a sample, and keeping every one across a large trace set
// would hold on to millions of floats for a diagnostic.
const maxGapSamples = 2000

// clientSpanStat is what one operation looks like across every trace where the
// structural test called it the client half of a remote call.
//
// The structural test - same-service parent, exactly one child, child elsewhere
// - cannot tell a client stub from a real method that happens to make a single
// downstream call. Two things separate them in practice. A stub usually carries
// the same operation name as the callee, because both sides of the wire are
// named for the same RPC. And a stub spends its whole duration waiting, so its
// callee accounts for nearly all of it, whereas a real method does work of its
// own that the callee cannot explain.
//
// Neither is conclusive alone, which is why both are reported side by side.
type clientSpanStat struct {
	Service string
	Op      string
	// Total times this operation was classified as a client span.
	Total int
	// NameMatches counts how often the callee carried the same operation name.
	NameMatches int
	// Callees is how many times each distinct callee was wrapped.
	Callees map[string]int
	// gaps holds the share of the client span's duration the callee did not
	// account for, as a percentage.
	gaps []float64
}

// observeClientSpan records one span the structural test classified as a client
// half, against the callee it wraps.
func (d *TraceDiagnostics) observeClientSpan(service, op, callee string, nameMatches bool, clientUs, calleeUs uint64) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	key := service + "\x00" + op
	st, ok := d.clients[key]
	if !ok {
		st = &clientSpanStat{Service: service, Op: op, Callees: make(map[string]int)}
		d.clients[key] = st
	}
	st.Total++
	if nameMatches {
		st.NameMatches++
	}
	st.Callees[callee]++
	if clientUs > 0 && len(st.gaps) < maxGapSamples {
		// Compared before subtracting: these are unsigned, and a callee that
		// outlived its caller would wrap around rather than go negative.
		gap := 0.0
		if clientUs > calleeUs {
			gap = 100 * float64(clientUs-calleeUs) / float64(clientUs)
		}
		st.gaps = append(st.gaps, gap)
	}
}

// ClientSpanReport lists the operations the structural test treats as client
// halves, so the ones that should not be collapsed can be picked out.
//
// Read it as two columns: an operation that always matches its callee's name and
// leaves little unaccounted for is a stub, and collapsing it is right. One that
// never matches and leaves most of its duration unaccounted for is a real method
// making a single call, and collapsing it deletes an API and moves its work into
// the caller.
func (d *TraceDiagnostics) ClientSpanReport() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.clients) == 0 {
		return
	}

	stats := make([]*clientSpanStat, 0, len(d.clients))
	for _, st := range d.clients {
		stats = append(stats, st)
	}
	// Least name agreement first, then most frequent: the operations most likely
	// to be misclassified, and among those the ones that matter most.
	sort.Slice(stats, func(i, j int) bool {
		mi := float64(stats[i].NameMatches) / float64(stats[i].Total)
		mj := float64(stats[j].NameMatches) / float64(stats[j].Total)
		if mi != mj {
			return mi < mj
		}
		if stats[i].Total != stats[j].Total {
			return stats[i].Total > stats[j].Total
		}
		return stats[i].Service+stats[i].Op < stats[j].Service+stats[j].Op
	})

	var matched, unmatched int
	for _, st := range stats {
		matched += st.NameMatches
		unmatched += st.Total - st.NameMatches
	}

	log.Println("client-span report: operations the structural test collapses")
	log.Printf("  %d operations, %d spans total: %d named like their callee, %d not",
		len(stats), matched+unmatched, matched, unmatched)
	log.Printf("  %-42s %7s %7s %7s %8s", "SERVICE_OPERATION", "SPANS", "NAME%", "CALLEES", "UNACCT%")

	rows := d.ClientSpanRows
	if rows == 0 {
		rows = 40
	}
	for i, st := range stats {
		if i >= rows {
			log.Printf("  ... %d more operations; raise ClientSpanRows to see them", len(stats)-rows)
			break
		}
		name := st.Service + "_" + st.Op
		if len(name) > 42 {
			name = name[:39] + "..."
		}
		log.Printf("  %-42s %7d %6.0f%% %7d %7.0f%%",
			name, st.Total,
			100*float64(st.NameMatches)/float64(st.Total),
			len(st.Callees),
			median(st.gaps))
	}
}

// median of an unsorted sample, or 0 for an empty one.
func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[len(s)/2]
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
	d.counts()
	// Reported after the counts, and outside the lock it takes for itself.
	d.ClientSpanReport()
}

// counts logs how many times each scenario fired.
func (d *TraceDiagnostics) counts() {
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

	// The trace as recorded, before client halves were collapsed. Needed because
	// a client span's callee is not reachable through the resolved graph - that
	// is the whole point of the resolution - and because a report naming only
	// resolved spans cannot be checked against the trace file by hand.
	rawKids := make(map[string][]string, len(t.Spans))
	for i := range t.Spans {
		if parent, ok := childOfParent(t.Spans[i]); ok {
			rawKids[parent] = append(rawKids[parent], t.Spans[i].SpanID)
		}
	}

	// A name that says which API this is, in the form the topology will use.
	name := func(s *Span) string {
		return apiName(analysis.ProcMap[s.Process], s.OperationName, tg.QualifyAPINames)
	}

	for i := range t.Spans {
		s := &t.Spans[i]
		if s.Role == RoleClient && len(rawKids[s.SpanID]) == 1 {
			if callee, ok := spans[rawKids[s.SpanID][0]]; ok {
				d.observeClientSpan(
					analysis.ProcMap[s.Process], s.OperationName, name(callee),
					s.OperationName == callee.OperationName, s.Duration, callee.Duration)
			}
		}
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
		// The span ids reported are the raw children, not the resolved callees:
		// where a client half was collapsed the callee id does not appear under
		// this parent in the trace file, and an id that cannot be found in the
		// JSON makes the report impossible to check.
		via := make(map[string][]string, len(children))
		for _, childID := range children {
			child, ok := spans[childID]
			if !ok {
				continue
			}
			callee := name(child)
			counts[callee]++
			id := childID
			if parentOfChild, ok := rawParentUnder(rawKids, parentID, childID); ok {
				id = parentOfChild
			}
			via[callee] = append(via[callee], id)
		}
		for callee, n := range counts {
			if n > 1 {
				d.report(DiagRepeatedCall, file, t.TraceID,
					fmt.Sprintf("span=%s %s calls %s %d times in one invocation, via spans %s",
						parentID, name(parent), callee, n, strings.Join(via[callee], ", ")))
			}
			if callee == name(parent) {
				d.report(DiagSelfCall, file, t.TraceID,
					fmt.Sprintf("span=%s %s calls itself, via spans %s",
						parentID, name(parent), strings.Join(via[callee], ", ")))
			}
		}
	}
}

// rawParentUnder finds the span directly under parentID that leads to childID in
// the trace as recorded. For a call whose client half was collapsed that is the
// client span; otherwise it is the child itself.
func rawParentUnder(rawKids map[string][]string, parentID string, childID string) (string, bool) {
	for _, direct := range rawKids[parentID] {
		if direct == childID {
			return direct, true
		}
		for _, grandchild := range rawKids[direct] {
			if grandchild == childID {
				return direct, true
			}
		}
	}
	return "", false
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
