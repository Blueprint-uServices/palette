package opentelemetry

import (
	"encoding/csv"
	"encoding/json"
	"errors"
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
	return sanitizeServiceName(serviceName) + "_" + sanitizeOpName(opName)
}

type APIStats struct {
	Name     string
	ID       string
	Calls    int
	Execs    []float64
	OutCalls map[string]*OutcallStats
	FSM      *FSM
	Visits   []StateVisit
}

type StateVisit struct {
	StateID string
	Cost    uint64
	Calls   map[string]uint64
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

// synchronousChildren keeps the children the caller actually waited for
func synchronousChildren(parent Span, children []Span) []Span {
	kept := make([]Span, 0, len(children))
	for _, c := range children {
		if c.Duration <= parent.Duration {
			kept = append(kept, c)
		}
	}
	return kept
}

// clipToParent bounds a child's interval to its parent's span.
//
// A child cannot cost its parent wall-clock the parent did not spend, but the
// timestamps say otherwise often enough to matter: in the Uber dump 18.8% of
// children end after their parent does and 8.6% start after it has already
// finished, the worst by 115 seconds against a 519 microsecond parent. Left
// unclipped those end times set the state's cost, and 70% of all recorded cost
// was time outside the spans it was attributed to.
//
// The child is clipped rather than dropped so the call keeps its place in the
// topology with the probability the traces recorded. One that lies entirely
// outside collapses to a zero-length interval and contributes no time.
func clipToParent(parent Interval, child Interval) Interval {
	if child.Start < parent.Start {
		child.Start = parent.Start
	}
	if child.Start > parent.End {
		child.Start = parent.End
	}
	if child.End > parent.End {
		child.End = parent.End
	}
	if child.End < child.Start {
		child.End = child.Start
	}
	return child
}

// unionDuration is how long the intervals cover in total, counting overlap once.
//
// It is what a caller waited for a callee it called more than once in one step:
// two calls issued together cost the longer of them, not both added up.
func unionDuration(intervals []Interval) uint64 {
	if len(intervals) == 0 {
		return 0
	}
	sorted := make([]Interval, len(intervals))
	copy(sorted, intervals)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })

	total := uint64(0)
	cur := sorted[0]
	for _, iv := range sorted[1:] {
		if iv.Start > cur.End {
			total += cur.End - cur.Start
			cur = iv
			continue
		}
		if iv.End > cur.End {
			cur.End = iv.End
		}
	}
	return total + cur.End - cur.Start
}

// ownWorkChildren drops children that are the same operation as their parent.
//
// A span nested inside another span of the same operation in the same service is
// how deep the instrumentation goes, not a call the system makes. Read as a call
// it is one an API makes to itself, which the generated code issues as a direct
// method call on its own handler - so the API re-enters, walks its automaton to
// the same state and calls itself again, unboundedly.
//
// The child is dropped, not the span, so its time stays inside the parent: it no
// longer bounds a state or subtracts from the gaps, and is counted as work the
// parent did, which is what it is.
//
// The comparison must name the child the same way the parent was named. With
// qualified names the parent is "<service>_<Op>", so comparing a bare operation
// name would never match and the filter would quietly do nothing.
func ownWorkChildren(children []Span, api string, service string, procMap map[string]string, qualifyNames bool) []Span {
	kept := make([]Span, 0, len(children))
	for _, c := range children {
		c_service := procMap[c.Process]
		if c_service == service && apiName(c_service, c.OperationName, qualifyNames) == api {
			continue
		}
		kept = append(kept, c)
	}
	return kept
}

func findIntervalGaps(base Interval, children []Interval) []Interval {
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

func (ss *SystemStats) AddSpan(span Span, children []Span, procMap map[string]string, qualifyNames bool) {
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
	api_name := apiName(service_name, span.OperationName, qualifyNames)
	if _, ok := stats.APIs[api_name]; !ok {
		stats.APIs[api_name] = &APIStats{Name: api_name, ID: api_name, Calls: 0, OutCalls: make(map[string]*OutcallStats), FSM: newFSM()}
	}
	api_stats := stats.APIs[api_name]
	// Increment the total number of calls
	api_stats.Calls += 1

	// Both filters govern everything below: the execution time, the state
	// boundaries, the outcalls and the causal data alike.
	children = synchronousChildren(span, children)
	children = ownWorkChildren(children, api_name, service_name, procMap, qualifyNames)

	// Calculate operation standalone execution time
	end_time := span.StartTime + span.Duration
	itvl := Interval{Start: span.StartTime, End: end_time}
	child_itvls := []Interval{}
	for _, c := range children {
		iv := clipToParent(itvl, Interval{Start: c.StartTime, End: c.StartTime + c.Duration})
		child_itvls = append(child_itvls, iv)
	}

	free_itvls := findIntervalGaps(itvl, child_itvls)
	exec := uint64(0)
	for _, itvl := range free_itvls {
		exec += itvl.End - itvl.Start
	}

	// Process the outgoing calls
	for _, c := range children {
		c_service := procMap[c.Process]
		child_opname := apiName(c_service, c.OperationName, qualifyNames)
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
	pending_calls := map[string][]Interval{}
	var pending_end uint64
	boundary := span.StartTime

	recordVisit := func(state_id string) {
		cost := uint64(0)
		if pending_end > boundary {
			cost = pending_end - boundary
		}
		calls := make(map[string]uint64, len(pending_calls))
		for k, v := range pending_calls {
			calls[k] = unionDuration(v)
		}
		api_stats.Visits = append(api_stats.Visits,
			StateVisit{StateID: state_id, Cost: cost, Calls: calls})
		if pending_end > boundary {
			boundary = pending_end
		}
		pending_calls = map[string][]Interval{}
	}

	for _, c := range children {
		c_service := procMap[c.Process]
		child_opname := apiName(c_service, c.OperationName, qualifyNames)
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
			recordVisit(state_id)

			// Reset pending children
			pending_children = []string{oc_id}
			prev_state = state_id
		}

		c_itvl := clipToParent(itvl, Interval{Start: c.StartTime, End: c.StartTime + c.Duration})
		pending_calls[oc_id] = append(pending_calls[oc_id], c_itvl)
		if c_itvl.End > pending_end {
			pending_end = c_itvl.End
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
	if end_time > pending_end {
		pending_end = end_time
	}
	recordVisit(final_state_id)

	api_stats.Execs = append(api_stats.Execs, float64(exec))
}

// StateKeySep joins an API id to a state id to make a key unique across the
// system, and StateCostColumn names the value a state's model predicts.
const (
	StateKeySep     = "::"
	StateCostColumn = "__cost"
	// OverheadStateKey holds the transport-cost measurements, which belong to no
	// state.
	OverheadStateKey = "__overheads"
)

// overheadObs is one measurement of how much longer a caller waited for a call
// than the callee's own span lasted, the transport cost of one remote call.
// Unlike a state visit it belongs to no state, so it is carried separately and
// written under a reserved key.
type overheadObs struct {
	Op    string
	Value uint64
}

type TopologyGenerator struct {
	Stats       *SystemStats
	overheadMux sync.Mutex
	overheads   []overheadObs
	// NetworkOverheadUs is an estimate, in microseconds, of the network and
	// serialization cost of one remote call. It is used for calls
	// whose traces carry no client span. Zero leaves call latency equal to the
	// callee's own duration.
	NetworkOverheadUs uint64
	TracesSeen        atomic.Int64
	// MaxFilteredShare is the share of traces that may be filtered out before
	// parsing raises an error.
	MaxFilteredShare float64
	// statesFinal records that GenerateTopology has run, and with it the state
	// merge. Visits are recorded during parsing under pre-merge ids, so the
	// causal data can only be written once those ids can be resolved.
	statesFinal bool
	// filtered holds the id of every excluded trace.
	filteredMux sync.Mutex
	filtered    []string
	// QualifyAPINames prefixes every API with the service that exposes it.
	QualifyAPINames bool
}

func NewTopologyGenerator() *TopologyGenerator {
	tg := &TopologyGenerator{
		Stats:            &SystemStats{Services: make(map[string]*ServiceStats)},
		MaxFilteredShare: defaultMaxFilteredShare,
	}
	return tg
}

// GenerateCausalData writes one observation per PFA state visit.
func (tg *TopologyGenerator) GenerateCausalData(fname string) error {
	// Refuse rather than silently write pre-merge state ids. MergeDisjointSiblingStates
	// runs inside GenerateTopology, and until it has, ResolveState cannot map a
	// visit onto the state that survived - so every observation of a merged state
	// lands under an id no topology contains and is dropped by the fitter without
	// a word.
	if !tg.statesFinal {
		return errors.New("GenerateCausalData must run after GenerateTopology: " +
			"state ids recorded while parsing are only resolvable once the states have been merged")
	}

	file, err := os.Create(fname)
	if err != nil {
		return err
	}
	defer file.Close()

	writer := csv.NewWriter(file)
	if err := writer.Write([]string{"state", "visit", "column", "value"}); err != nil {
		return err
	}

	service_names := make([]string, 0, len(tg.Stats.Services))
	for name := range tg.Stats.Services {
		service_names = append(service_names, name)
	}
	sort.Strings(service_names)

	for _, service_name := range service_names {
		service := tg.Stats.Services[service_name]
		api_names := make([]string, 0, len(service.APIs))
		for name := range service.APIs {
			api_names = append(api_names, name)
		}
		sort.Strings(api_names)

		for _, api_name := range api_names {
			api := service.APIs[api_name]
			visit := 0
			for _, v := range api.Visits {
				state := api.ID + StateKeySep + api.FSM.ResolveState(v.StateID)
				id := strconv.Itoa(visit)
				visit++

				// The state's own cost is what the model predicts.
				if err := writer.Write([]string{state, id, StateCostColumn,
					strconv.FormatUint(v.Cost, 10)}); err != nil {
					return err
				}
				calls := make(map[string]uint64, len(v.Calls))
				for oc, dur := range v.Calls {
					name := oc
					if stats, ok := api.OutCalls[oc]; ok {
						name = stats.APIName
					}
					calls[name] += dur
				}
				names := make([]string, 0, len(calls))
				for name := range calls {
					names = append(names, name)
				}
				sort.Strings(names)
				for _, name := range names {
					if err := writer.Write([]string{state, id, name + "_call_latency",
						strconv.FormatUint(calls[name], 10)}); err != nil {
						return err
					}
				}
			}
		}
	}

	tg.overheadMux.Lock()
	overheads := make([]overheadObs, len(tg.overheads))
	copy(overheads, tg.overheads)
	tg.overheadMux.Unlock()
	sort.Slice(overheads, func(i, j int) bool { return overheads[i].Op < overheads[j].Op })
	for i, ov := range overheads {
		if err := writer.Write([]string{OverheadStateKey, strconv.Itoa(i),
			ov.Op + "_overhead", strconv.FormatUint(ov.Value, 10)}); err != nil {
			return err
		}
	}

	writer.Flush()
	return writer.Error()
}

func (tg *TopologyGenerator) ParseTraceFile(tf *TracesFile) error {
	analysis := make([]traceAnalysis, len(tf.Traces))
	for i := range tf.Traces {
		analysis[i] = analyzeTrace(&tf.Traces[i], tg.NetworkOverheadUs)
	}

	// After the analysis, because one of the checks reads the roles it assigns.
	markUnusableTraces(tf.Traces)

	for i := range tf.Traces {
		t := &tf.Traces[i]
		analysis := analysis[i]

		tg.TracesSeen.Add(1)
		if t.Skipped {
			tg.filteredMux.Lock()
			tg.filtered = append(tg.filtered, t.TraceID)
			tg.filteredMux.Unlock()
			continue
		}

		span_map := make(map[string]Span, len(t.Spans))
		for _, span := range t.Spans {
			span_map[span.SpanID] = span
		}

		for spanid, children := range analysis.Graph {
			span := span_map[spanid]
			children_spans := []Span{}
			for _, c := range children {
				children_spans = append(children_spans, span_map[c])
			}
			tg.Stats.AddSpan(span, children_spans, analysis.ProcMap, tg.QualifyAPINames)
		}

		for _, span := range t.Spans {
			if span.Skipped() {
				continue
			}
			ov, ok := analysis.Overhead[span.SpanID]
			if !ok {
				continue
			}
			tg.overheadMux.Lock()
			tg.overheads = append(tg.overheads,
				overheadObs{Op: apiName(analysis.ProcMap[span.Process],
					span.OperationName, tg.QualifyAPINames), Value: ov})
			tg.overheadMux.Unlock()
		}
	}

	return nil
}

// FilterReport returns the id of every trace excluded from this parse.
func (tg *TopologyGenerator) FilterReport() []string {
	tg.filteredMux.Lock()
	defer tg.filteredMux.Unlock()

	dropped := make([]string, len(tg.filtered))
	copy(dropped, tg.filtered)
	sort.Strings(dropped)
	return dropped
}

func (tg *TopologyGenerator) WriteFilterReport(fname string) error {
	blob, err := json.MarshalIndent(tg.FilterReport(), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(fname, append(blob, '\n'), 0644)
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
				err = tg.ParseTraceFile(tf)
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

	if dropped := len(tg.FilterReport()); dropped > 0 {
		seen := tg.TracesSeen.Load()
		share := float64(dropped) / float64(seen)
		log.Printf("filtered out %d of %d traces (%.2f%%)", dropped, seen, 100*share)
		if share > tg.MaxFilteredShare {
			return fmt.Errorf("filtered out %.1f%% of traces, above the %.1f%% limit; "+
				"raise -max_filtered_share if the dump is known to be this incomplete",
				100*share, 100*tg.MaxFilteredShare)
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
		service.FullName = name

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
				oc.Probability = int(100 * float64(ootcall.Calls) / float64(api.Calls))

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
					visits := stats.VisitCounts[child]
					if visits == 0 {
						visits = stats.Count
					}
					fsm_oc.Probability = float64(visits) / float64(stats.Count)
					fsm_oc.Calls = float64(stats.IndividualCounts[child]) / float64(visits)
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

	tg.statesFinal = true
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
