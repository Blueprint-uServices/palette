package opentelemetry

import (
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

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

type APIState struct {
	ID               string
	IsConcurrent     bool
	ChildrenOutcalls map[string]bool
}

func newAPIState(ID string, isConcurrent bool) *APIState {
	return &APIState{ID: ID, IsConcurrent: isConcurrent, ChildrenOutcalls: make(map[string]bool)}
}

func genStateID(outcalls []string) string {
	if len(outcalls) == 0 {
		return "leaf"
	}
	slices.Sort[[]string](outcalls)
	return strings.Join(outcalls, "||")
}

func (a *APIState) AddOutCalls(children []string) {
	for _, child := range children {
		a.ChildrenOutcalls[child] = true
	}
}

type StateStats struct {
	Count            int64
	TransitionCounts map[string]int64
}

type FSM struct {
	States map[string]*APIState   // All possible states for the API
	SStats map[string]*StateStats // Statistics stored for a state
}

func newFSM() *FSM {
	fsm := &FSM{States: make(map[string]*APIState), SStats: make(map[string]*StateStats)}
	fsm.States["start"] = newAPIState("start", false) // Add a default start state
	fsm.SStats["start"] = &StateStats{TransitionCounts: make(map[string]int64)}
	return fsm
}

func (f *FSM) UpdateStateCounts(src_state string, dst_state string) {
	src_stats := f.SStats[src_state]
	dst_stats := f.SStats[dst_state]
	dst_stats.Count += 1
	if v, ok := src_stats.TransitionCounts[dst_state]; !ok {
		src_stats.TransitionCounts[dst_state] = 1
	} else {
		src_stats.TransitionCounts[dst_state] = v + 1
	}
}

func (f *FSM) AddNewState(state *APIState) {
	f.States[state.ID] = state
	f.SStats[state.ID] = &StateStats{TransitionCounts: make(map[string]int64)}
}

func (f *FSM) visit(name string, visited map[string]bool) {
	if _, ok := visited[name]; ok {
		return
	}
	visited[name] = true
	stats := f.SStats[name]
	fmt.Println("Total ", name, " visits: ", stats.Count)
	for dst_name, count := range stats.TransitionCounts {
		fmt.Println(name, "->", dst_name, " : ", count)
	}
	for dst_name, _ := range stats.TransitionCounts {
		f.visit(dst_name, visited)
	}
}

func (f *FSM) Print() {
	start_state := "start"
	visited := make(map[string]bool)
	f.visit(start_state, visited)
}

type OutcallStats struct {
	ServiceName string
	APIName     string
	Calls       int
}

func getOutCallID(serviceName string, APIName string) string {
	return "s_" + serviceName + "_a_" + APIName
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

func (ss *SystemStats) AddSpan(span Span, children []Span, procMap map[string]string) {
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
	api_name := sanitizeOpName(span.OperationName)
	if _, ok := stats.APIs[api_name]; !ok {
		stats.APIs[api_name] = &APIStats{Name: api_name, ID: api_name, Calls: 0, OutCalls: make(map[string]*OutcallStats), FSM: newFSM()}
	}
	api_stats := stats.APIs[api_name]
	// Increment the total number of calls
	api_stats.Calls += 1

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

	// Process the outgoing calls
	for _, c := range children {
		c_service := procMap[c.Process]
		child_opname := sanitizeOpName(c.OperationName)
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
	concurrency_threshold := uint64(100)
	isConcurrent := func(s1 *Span, s2 *Span) bool {
		if s1 == nil || s2 == nil {
			return true
		}
		return (s2.StartTime - s1.StartTime) < concurrency_threshold
	}

	// Start from the existing start state
	prev_state := "start"
	var prev_span *Span
	var pending_children []string
	for _, c := range children {
		c_service := procMap[c.Process]
		child_opname := sanitizeOpName(c.OperationName)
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
			api_stats.FSM.UpdateStateCounts(prev_state, state_id)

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
	api_stats.FSM.UpdateStateCounts(prev_state, final_state_id)

	api_stats.Execs = append(api_stats.Execs, float64(exec))
}

type TopologyGenerator struct {
	Stats *SystemStats
}

func NewTopologyGenerator() *TopologyGenerator {
	tg := &TopologyGenerator{
		Stats: &SystemStats{Services: make(map[string]*ServiceStats)},
	}
	return tg
}

func (tg *TopologyGenerator) ParseTraceFile(tf *TracesFile) error {
	for _, t := range tf.Traces {
		procMap := make(map[string]string)
		for pname, proc := range t.Processes {
			procMap[pname] = sanitizeServiceName(proc.ServiceName)
		}
		spanMap := make(map[string]Span)
		for _, span := range t.Spans {
			spanMap[span.SpanID] = span
		}
		span_graph := buildGraph(t.Spans)
		for spanid, children := range span_graph {
			span := spanMap[spanid]
			children_spans := []Span{}
			for _, c := range children {
				children_spans = append(children_spans, spanMap[c])
			}
			tg.Stats.AddSpan(span, children_spans, procMap)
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

			for id, ootcall := range api_stats.OutCalls {
				oc := topology.Outcall{}
				oc.ID = id
				oc.ServiceName = ootcall.ServiceName
				oc.APIName = ootcall.APIName
				oc.Probability = int(100 * float64(ootcall.Calls) / float64(api.Calls))

				api.Outcalls = append(api.Outcalls, oc)
			}

			service.APIs = append(service.APIs, api)
			api_stats.FSM.Print()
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
