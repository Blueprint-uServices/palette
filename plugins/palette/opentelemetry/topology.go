package opentelemetry

import (
	"encoding/csv"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

// defaultMaxIncompleteShare limits how much of a trace set may be discarded as
// incomplete before parsing raises an error. See TopologyGenerator.MaxIncompleteShare.
const defaultMaxIncompleteShare = 0.05

type OutcallStats struct {
	ServiceName string
	APIName     string
	Calls       int
}

func getOutCallID(serviceName string, APIName string) string {
	return "s_" + serviceName + "_a_" + APIName
}

func apiName(serviceName string, opName string, qualify bool) string {
	if !qualify {
		return sanitizeOpName(opName)
	}
	// The service half goes through the identifier sanitiser too: it becomes part
	// of a Go method name here, whereas on its own it only ever names a service.
	return sanitizeIdent(sanitizeServiceName(serviceName)) + "_" + sanitizeOpName(opName)
}

type APIStats struct {
	Name     string
	ID       string
	Calls    int
	Execs    []float64
	OutCalls map[string]*OutcallStats
	FSM      *FSM
}

func (a *APIStats) CalcExec() float64 {
	var exec float64

	for _, e := range a.Execs {
		exec += e
	}

	if len(a.Execs) > 0 {
		exec = exec / float64(len(a.Execs))
	}

	return exec
}

type ServiceStats struct {
	Name string
	APIs map[string]*APIStats
}

type SystemStats struct {
	m        sync.RWMutex
	Services map[string]*ServiceStats
}

type Interval struct {
	Start uint64
	End   uint64
}

func findIntervalGaps(base Interval, children []Interval) []Interval {
	// A child is only evidence about time spent inside its parent for the part of
	// it that lies within the parent. Clipping first keeps a child whose clock is
	// skewed from carving out a gap longer than the span it belongs to, which
	// would otherwise be counted as execution time the API never spent.
	clipped := make([]Interval, 0, len(children))
	for _, iv := range children {
		if iv.Start < base.Start {
			iv.Start = base.Start
		}
		if iv.End > base.End {
			iv.End = base.End
		}
		if iv.Start < iv.End {
			clipped = append(clipped, iv)
		}
	}
	children = clipped

	sort.Slice(children, func(i, j int) bool {
		return children[i].Start < children[j].Start
	})

	merged := []Interval{}
	for _, iv := range children {
		if len(merged) == 0 || iv.Start > merged[len(merged)-1].End {
			merged = append(merged, iv)
		} else {
			last := &merged[len(merged)-1]
			if iv.End > last.End {
				last.End = iv.End
			}
		}
	}

	// Step 3: Subtract merged intervals from base
	var result []Interval
	current := base.Start
	for _, iv := range merged {
		if iv.Start > current {
			result = append(result, Interval{Start: current, End: iv.Start})
		}
		if iv.End > current {
			current = iv.End
		}
	}
	if current < base.End {
		result = append(result, Interval{Start: current, End: base.End})
	}

	return result
}

func (ss *SystemStats) AddSpan(span Span, children []Span, procMap map[string]string, qualify bool) {
	ss.m.Lock()
	defer ss.m.Unlock()
	// Get the corresponding service name from the process
	service_name := procMap[span.Process]

	// Get the stats object associated with the service
	if _, ok := ss.Services[service_name]; !ok {
		ss.Services[service_name] = &ServiceStats{Name: service_name, APIs: make(map[string]*APIStats)}
	}
	stats := ss.Services[service_name]

	// Get the operation level stats objects
	api_name := apiName(service_name, span.OperationName, qualify)
	if _, ok := stats.APIs[api_name]; !ok {
		stats.APIs[api_name] = &APIStats{Name: api_name, ID: api_name, Calls: 0, OutCalls: make(map[string]*OutcallStats), FSM: newFSM()}
	}
	api_stats := stats.APIs[api_name]
	// Increment the total number of calls
	api_stats.Calls += 1

	// A call the caller blocked on cannot outlast the caller, so a child whose
	// span is longer than its parent's is asynchronous: the caller handed the work
	// off and returned. These traces label such work CHILD_OF rather than
	// FOLLOWS_FROM, so the reference type does not distinguish it and the durations
	// have to. Durations are measured on a single host, which is what makes this
	// test survive the clock skew between services - skew shifts a span's start and
	// end but cannot stretch how long it took.
	//
	// Asynchronous work is dropped here rather than further down, so it counts
	// neither as an outcall the caller waits for nor as time subtracted from the
	// caller's own execution.
	synchronous := make([]Span, 0, len(children))
	for _, c := range children {
		if c.Duration <= span.Duration {
			synchronous = append(synchronous, c)
		}
	}
	children = synchronous

	// Calculate operation standalone execution time
	end_time := span.StartTime + span.Duration
	itvl := Interval{Start: span.StartTime, End: end_time}
	child_itvls := []Interval{}
	for _, c := range children {
		iv := Interval{Start: c.StartTime, End: c.StartTime + c.Duration}
		child_itvls = append(child_itvls, iv)
	}

	free_itvls := findIntervalGaps(itvl, child_itvls)
	exec := uint64(0)
	for _, itvl := range free_itvls {
		exec += itvl.End - itvl.Start
	}

	// A child in the same service carrying the same operation name is one span
	// nested inside another span of the same operation - instrumentation depth,
	// not a call the system makes. Modelled as an outcall it becomes a method
	// calling itself. It still counts against exec below, because its time really
	// was spent inside the parent.
	isSelf := func(c Span) bool {
		c_service := procMap[c.Process]
		return c_service == service_name && apiName(c_service, c.OperationName, qualify) == api_name
	}

	// Process the outgoing calls
	for _, c := range children {
		if isSelf(c) {
			continue
		}
		c_service := procMap[c.Process]
		child_opname := apiName(c_service, c.OperationName, qualify)
		oc_id := getOutCallID(c_service, child_opname)

		if _, ok := api_stats.OutCalls[oc_id]; !ok {
			api_stats.OutCalls[oc_id] = &OutcallStats{ServiceName: c_service, APIName: child_opname}
		}
		outcall_stats := api_stats.OutCalls[oc_id]
		outcall_stats.Calls += 1
	}

	// Sort all children based on start time
	slices.SortFunc(children, func(a Span, b Span) int {
		if a.StartTime < b.StartTime {
			return -1
		}
		return 1
	})
	isConcurrent := func(s1 *Span, s2 *Span) bool {
		if s1 == nil || s2 == nil {
			return true
		}
		return s2.StartTime < (s1.StartTime + s1.Duration)
	}

	// Start from the existing start state
	prev_state := "start"
	prev_stats := api_stats.FSM.SStats[prev_state]
	prev_stats.Count += 1
	var prev_span *Span
	var pending_children []string
	for _, c := range children {
		// Skipped here as well as above: the PFA names its outcalls, and a state
		// referring to one that OutCalls does not hold fails at generation.
		if isSelf(c) {
			continue
		}
		c_service := procMap[c.Process]
		child_opname := apiName(c_service, c.OperationName, qualify)
		oc_id := getOutCallID(c_service, child_opname)
		if isConcurrent(prev_span, &c) {
			pending_children = append(pending_children, oc_id)
		} else {
			state_id := genStateID(pending_children)
			if _, ok := api_stats.FSM.States[state_id]; !ok {
				concurrency := len(pending_children) > 1
				new_state := newAPIState(state_id, concurrency)
				new_state.AddOutCalls(pending_children)
				api_stats.FSM.AddNewState(new_state)
			}

			// Update transition from previous state to this new state
			api_stats.FSM.UpdateStateCounts(prev_state, state_id, pending_children)

			// Reset pending children
			pending_children = []string{oc_id}
			prev_state = state_id
		}

		prev_span = &c
	}
	final_state_id := genStateID(pending_children)
	if _, ok := api_stats.FSM.States[final_state_id]; !ok {
		concurrency := len(pending_children) > 1
		final_state := newAPIState(final_state_id, concurrency)
		final_state.AddOutCalls(pending_children)
		api_stats.FSM.AddNewState(final_state)
	}
	api_stats.FSM.UpdateStateCounts(prev_state, final_state_id, pending_children)

	api_stats.Execs = append(api_stats.Execs, float64(exec))
}

type CSVCol struct {
	Name  string
	Value uint64
}

type CSVRow struct {
	TraceId string
	Cols    map[string]CSVCol
}

type CausalData struct {
	Rows     map[string]CSVRow
	ColNames map[string]bool
	Mux      sync.RWMutex
}

type TopologyGenerator struct {
	Stats      *SystemStats
	CausalData *CausalData
	// RPCOverheadUs is an estimate, in microseconds, of the network and
	// serialization cost of one remote call. It is used for calls
	// whose traces carry no client span. Zero leaves call latency equal to the
	// callee's own duration.
	RPCOverheadUs   uint64
	TracesSeen      atomic.Int64
	TracesDropped   atomic.Int64
	QualifyAPINames bool

	// DetectClientSpans identifies the client half of a remote call and collapses
	// it into the callee, so a caller's model is fitted against what it waited
	// for rather than what the callee worked. On by default. Turn it off for
	// traces that instrument internal operations, where the structural test
	// cannot tell a stub from an ordinary nested call; see spanRole.
	DetectClientSpans bool

	// MaxIncompleteShare is how much of a trace set may be dropped as incomplete
	// before parsing gives up. The evidence for incompleteness assumes an
	// operation either always calls out or never does, which real traces break
	// with conditional calls, so raise it rather than reading the drops as loss.
	MaxIncompleteShare float64

	// Diagnostics, when set, reports where the traces contain things the model
	// cannot represent exactly, down to the file and trace id. Nil disables it.
	Diagnostics *TraceDiagnostics
}

func NewTopologyGenerator() *TopologyGenerator {
	causal_data := CausalData{Rows: make(map[string]CSVRow), ColNames: make(map[string]bool)}
	tg := &TopologyGenerator{
		Stats:              &SystemStats{Services: make(map[string]*ServiceStats)},
		CausalData:         &causal_data,
		MaxIncompleteShare: defaultMaxIncompleteShare,
		DetectClientSpans:  true,
	}
	return tg
}

func (tg *TopologyGenerator) GenerateCausalData(fname string) error {
	file, err := os.Create(fname)
	if err != nil {
		return err
	}
	defer file.Close()

	writer := csv.NewWriter(file)

	// Transform this into a slice because maps in go are randomly ordered
	col_names_list := []string{}
	for col_name := range tg.CausalData.ColNames {
		col_names_list = append(col_names_list, col_name)
	}

	header := []string{"trace_id"}
	header = append(header, col_names_list...)
	writer.Write(header)

	for _, row := range tg.CausalData.Rows {
		row_records := []string{row.TraceId}
		for _, col_name := range col_names_list {
			col, ok := row.Cols[col_name]
			if ok {
				row_records = append(row_records, strconv.FormatUint(col.Value, 10))
			} else {
				row_records = append(row_records, "NaN")
			}
		}
		writer.Write(row_records)
	}

	writer.Flush()

	return nil
}

func (tg *TopologyGenerator) ParseTraceFile(tf *TracesFile, file string) error {
	analysis := make([]traceAnalysis, len(tf.Traces))
	for i := range tf.Traces {
		analysis[i] = analyzeTrace(&tf.Traces[i], tg.RPCOverheadUs, tg.DetectClientSpans)
	}

	rpcOps := rpcClientOps(tf.Traces)
	markIncompleteTraces(tf.Traces, rpcOps)

	for i := range tf.Traces {
		t := &tf.Traces[i]
		analysis := analysis[i]

		tg.TracesSeen.Add(1)
		if t.Skipped {
			tg.TracesDropped.Add(1)
			tg.diagnoseIncomplete(file, t, analysis, rpcOps)
			continue
		}

		tg.diagnose(file, t, analysis)

		span_map := make(map[string]Span, len(t.Spans))
		for _, span := range t.Spans {
			span_map[span.SpanID] = span
		}

		for spanid, children := range analysis.Graph {
			span, ok := span_map[spanid]
			if !ok {
				// A parent id the trace references but does not contain, which
				// sampling and truncation both produce. buildGraph keys the graph
				// on whatever a CHILD_OF reference names, so such an id becomes a
				// key with no span behind it, and reading it back gives a zero
				// Span: no service, no operation, and a start time of zero against
				// which every child looks like a gap the width of its own absolute
				// timestamp. Left in, one such id per trace set collects every
				// orphan into a nameless service holding an API called _Base whose
				// exec runs to tens of thousands of years.
				//
				// Skipping it makes those children roots, which is what they are.
				continue
			}
			children_spans := []Span{}
			for _, c := range children {
				children_spans = append(children_spans, span_map[c])
			}
			tg.Stats.AddSpan(span, children_spans, analysis.ProcMap, tg.QualifyAPINames)
		}

		// Parse rows for causal data
		for _, span := range t.Spans {
			// A skipped span is the caller waiting, not work any service did.
			if span.Skipped() {
				continue
			}

			op := apiName(analysis.ProcMap[span.Process], span.OperationName, tg.QualifyAPINames)

			tg.CausalData.Mux.Lock()
			_, ok := tg.CausalData.Rows[t.TraceID]
			if !ok {
				row := CSVRow{TraceId: t.TraceID, Cols: make(map[string]CSVCol)}
				tg.CausalData.Rows[t.TraceID] = row
			}

			col := CSVCol{Name: op, Value: span_map[span.SpanID].Duration}
			tg.CausalData.Rows[t.TraceID].Cols[op] = col
			tg.CausalData.ColNames[op] = true

			call_col := op + "_call_latency"
			tg.CausalData.Rows[t.TraceID].Cols[call_col] = CSVCol{Name: call_col, Value: analysis.CallLatency[span.SpanID]}
			tg.CausalData.ColNames[call_col] = true

			if ov, ok := analysis.Overhead[span.SpanID]; ok {
				ov_col := op + "_overhead"
				tg.CausalData.Rows[t.TraceID].Cols[ov_col] = CSVCol{Name: ov_col, Value: ov}
				tg.CausalData.ColNames[ov_col] = true
			}
			tg.CausalData.Mux.Unlock()
		}
	}

	return nil
}

func (tg *TopologyGenerator) ParseTraces(folder string) error {
	var wg sync.WaitGroup
	ch := make(chan string)

	// Use 500 goroutines in parallel (Could increase this somehow)
	for i := 0; i < 500; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			for path := range ch {
				tf, err := ParseTraceFile(path)
				if err != nil {
					log.Println(err)
				}
				err = tg.ParseTraceFile(tf, path)
				if err != nil {
					log.Println(err)
				}
			}
		}()
	}

	filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if d == nil {
			return nil
		}
		if !d.IsDir() && filepath.Ext(d.Name()) == ".json" {
			ch <- path
		}
		return nil
	})

	close(ch)
	wg.Wait()

	tg.Diagnostics.Summary()

	if dropped := tg.TracesDropped.Load(); dropped > 0 {
		seen := tg.TracesSeen.Load()
		share := float64(dropped) / float64(seen)
		log.Printf("dropped %d of %d traces (%.2f%%) as incomplete", dropped, seen, 100*share)
		if share > tg.MaxIncompleteShare {
			return fmt.Errorf("discarded %.1f%% of traces as incomplete, above the %.0f%% limit; raise MaxIncompleteShare if these are conditional calls rather than lost spans", 100*share, 100*tg.MaxIncompleteShare)
		}
	}
	return nil
}

func (tg *TopologyGenerator) GenerateTopology() (*topology.Topology, error) {
	var topo topology.Topology

	// Convert stats to topology
	for name, s := range tg.Stats.Services {
		service := topology.Service{}
		service.Name = name

		for api_name, api_stats := range s.APIs {
			api := topology.API{}
			api.Name = api_name
			api.ID = api_name
			api.Calls = api_stats.Calls
			api.Exec = api_stats.CalcExec() / 1e3 // Convert to milliseconds as otel spans are in microseconds

			for _, ootcall := range api_stats.OutCalls {
				oc := topology.Outcall{}
				oc.ID = ootcall.APIName
				oc.ServiceName = ootcall.ServiceName
				oc.APIName = ootcall.APIName
				// Calls per invocation as a percentage, clamped at both ends.
				//
				// Above 100 means the callee is invoked several times per
				// invocation, which an at-most-once outcall cannot express; left
				// as it is it reaches the generated code as a Bernoulli
				// probability above one. Below 1 truncates to zero, which deletes
				// a path the traces did record rather than making it rare.
				oc.Probability = int(100 * float64(ootcall.Calls) / float64(api.Calls))
				if oc.Probability > 100 {
					oc.Probability = 100
				}
				if oc.Probability < 1 && ootcall.Calls > 0 {
					oc.Probability = 1
				}

				api.Outcalls = append(api.Outcalls, oc)
			}
			// Add API FSM
			api_stats.FSM.MergeDisjointSiblingStates()
			for state, state_data := range api_stats.FSM.States {
				stats := api_stats.FSM.SStats[state]
				s := topology.State{}
				s.ID = state_data.ID
				s.IsConcurrent = state_data.IsConcurrent
				s.Count = stats.Count
				for child, _ := range state_data.ChildrenOutcalls {
					fsm_oc := topology.FSMOutcall{}
					fsm_oc.Name = api_stats.OutCalls[child].APIName
					individual_count := stats.Count
					if s.IsConcurrent {
						individual_count = stats.IndividualCounts[child]
					}
					fsm_oc.Probability = float64(individual_count) / float64(stats.Count)
					s.Outcalls = append(s.Outcalls, fsm_oc)
				}
				for child, val := range stats.TransitionCounts {
					transition := topology.Transition{}
					transition.NextState = child
					transition.Probability = float64(val) / float64(stats.Count)
					s.Transitions = append(s.Transitions, transition)
				}

				api.PFA = append(api.PFA, s)
			}
			// Add API Causal graph for latency
			generateSimpleCausalGraph(&api, service.Name)

			service.APIs = append(service.APIs, api)

		}

		topo.Services = append(topo.Services, service)
	}

	return &topo, nil
}

func floatsToString(floats []float64) string {
	strs := make([]string, len(floats))
	for i, f := range floats {
		strs[i] = strconv.FormatFloat(f, 'f', -1, 64) // format with full precision
	}
	return strings.Join(strs, ",")
}

func (tg *TopologyGenerator) WriteCollectedDurations(dirname string) error {

	for name, s := range tg.Stats.Services {
		filename := filepath.Join(dirname, name+".txt")

		f, err := os.Create(filename)
		if err != nil {
			return err
		}
		defer f.Close()

		for api_name, api_stats := range s.APIs {
			res_string := api_name + ": " + floatsToString(api_stats.Execs)
			_, err := f.WriteString(res_string + "\n")
			if err != nil {
				return err
			}
		}
	}

	return nil
}
