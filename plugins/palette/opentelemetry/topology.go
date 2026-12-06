package opentelemetry

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"maps"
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

type APIStats struct {
	Storage     *topology.StorageOperation
	Name        string
	ID          string
	Calls       int
	Execs       []float64
	OutCalls    map[string]*OutcallStats
	FSM         *FSM
	Invocations []Invocation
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

func (ss *SystemStats) AddSpan(traceId string, span Span, children []Span, traceStats TraceStats) {
	ss.m.Lock()
	defer ss.m.Unlock()
	// Get the corresponding service name from the process
	service_name := traceStats.ProcMap[span.Process]

	// Get the stats object associated with the service
	if _, ok := ss.Services[service_name]; !ok {
		ss.Services[service_name] = &ServiceStats{Name: service_name, APIs: make(map[string]*APIStats)}
	}
	stats := ss.Services[service_name]

	// Get the operation level stats objects
	api_name := traceStats.APIName(span)
	if _, ok := stats.APIs[api_name]; !ok {
		stats.APIs[api_name] = &APIStats{Name: api_name, ID: api_name, Calls: 0, OutCalls: make(map[string]*OutcallStats), FSM: newFSM()}
	}
	api_stats := stats.APIs[api_name]
	if op, ok := traceStats.Storage[span.SpanID]; ok {
		api_stats.Storage = &op
	}
	// Increment the total number of calls
	api_stats.Calls += 1

	// Calculate operation standalone execution time
	end_time := span.StartTime + span.Duration
	itvl := Interval{Start: span.StartTime, End: end_time}
	child_itvls := []Interval{}
	for _, c := range children {
		iv := traceStats.EffectiveSpanIntervals[c.SpanID]
		child_itvls = append(child_itvls, iv)
	}

	free_itvls := findIntervalGaps(itvl, child_itvls)
	exec := uint64(0)
	for _, itvl := range free_itvls {
		exec += itvl.End - itvl.Start
	}

	// Process the outgoing calls
	for _, c := range children {
		c_service := traceStats.ProcMap[c.Process]
		child_opname := traceStats.APIName(c)
		oc_id := getOutCallID(c_service, child_opname)

		if _, ok := api_stats.OutCalls[oc_id]; !ok {
			api_stats.OutCalls[oc_id] = &OutcallStats{ServiceName: c_service, APIName: child_opname}
		}
		outcall_stats := api_stats.OutCalls[oc_id]
		outcall_stats.Calls += 1
	}

	// Sort all children based on start time
	slices.SortFunc(children, func(a Span, b Span) int {
		return cmp.Compare(traceStats.EffectiveSpanIntervals[a.SpanID].Start, traceStats.EffectiveSpanIntervals[b.SpanID].Start)
	})

	// Start from the existing start state
	prev_state := "start"
	prev_stats := api_stats.FSM.SStats[prev_state]
	prev_stats.Count += 1
	inv := Invocation{TraceID: traceId, SpanID: span.SpanID, Ancestors: traceStats.Ancestors[span.SpanID], Latency: span.Duration, LocalExec: exec}

	var pending_spans []Span
	var groupEnd uint64

	seen := map[string]int{}
	stateID := func(base string) string {
		seen[base]++
		if seen[base] == 1 {
			return base
		}
		return base + "#" + strconv.Itoa(seen[base])
	}

	closeState := func() {
		names := make([]string, 0, len(pending_spans))
		for _, p := range pending_spans {
			names = append(names, getOutCallID(traceStats.ProcMap[p.Process], traceStats.APIName(p)))
		}
		state_id := stateID(genStateID(names))
		if _, ok := api_stats.FSM.States[state_id]; !ok {
			new_state := newAPIState(state_id, len(pending_spans) > 1)
			new_state.AddOutCalls(names)
			api_stats.FSM.AddNewState(new_state)
		}
		api_stats.FSM.UpdateStateCounts(prev_state, state_id, names)

		visit := StateVisit{State: state_id}
		var first, last uint64
		for i, p := range pending_spans {
			iv := traceStats.EffectiveSpanIntervals[p.SpanID]
			if i == 0 || iv.Start < first {
				first = iv.Start
			}
			last = max(last, iv.End)
			ov, hasOv := traceStats.OutcallNetworkOverheads[p.SpanID]
			visit.Outcalls = append(visit.Outcalls, StateVisitOutcall{
				Callee:      traceStats.APIName(p),
				Latency:     iv.End - iv.Start,
				Overhead:    ov,
				HasOverhead: hasOv,
			})
		}
		visit.Cost = last - first
		inv.Visits = append(inv.Visits, visit)

		prev_state = state_id
	}

	for _, c := range children {
		iv := traceStats.EffectiveSpanIntervals[c.SpanID]
		if len(pending_spans) > 0 && iv.Start >= groupEnd {
			closeState()
			pending_spans = nil
			groupEnd = 0
		}
		pending_spans = append(pending_spans, c)
		groupEnd = max(groupEnd, iv.End)
	}
	closeState()
	api_stats.Invocations = append(api_stats.Invocations, inv)

	api_stats.Execs = append(api_stats.Execs, float64(exec))
	traceStats.LocalExecs[span.SpanID] = exec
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
	// NetworkOverheadUs is an estimate, in microseconds, of the network and
	// serialization cost of one remote call. It is used for calls
	// whose traces carry no client span. Zero leaves call latency equal to the
	// callee's own duration.
	NetworkOverheadUs uint64
	TracesSeen        atomic.Int64
	// MaxFilteredShare is the share of traces that may be filtered out before
	// parsing raises an error.
	MaxFilteredShare float64
	// filtered holds the id of every excluded trace.
	filteredMux   sync.Mutex
	filtered      []string
	SkewOverlapUs uint64
	skewMux       sync.Mutex
	skew          SkewStats
}

func NewTopologyGenerator() *TopologyGenerator {
	causal_data := CausalData{Rows: make(map[string]CSVRow), ColNames: make(map[string]bool)}
	tg := &TopologyGenerator{
		Stats:            &SystemStats{Services: make(map[string]*ServiceStats)},
		CausalData:       &causal_data,
		MaxFilteredShare: defaultMaxFilteredShare,
	}
	return tg
}

func (tg *TopologyGenerator) GenerateStateData(fname string) error {
	file, err := os.Create(fname)
	if err != nil {
		return err
	}
	defer file.Close()

	writer := csv.NewWriter(file)
	writer.Write([]string{"trace", "span", "api", "state", "column", "value"})
	us := func(v uint64) string { return strconv.FormatUint(v, 10) }

	for _, service_name := range slices.Sorted(maps.Keys(tg.Stats.Services)) {
		service := tg.Stats.Services[service_name]
		for _, api_name := range slices.Sorted(maps.Keys(service.APIs)) {
			api := service.APIs[api_name]
			slices.SortFunc(api.Invocations, func(a, b Invocation) int {
				return cmp.Or(cmp.Compare(a.TraceID, b.TraceID), cmp.Compare(a.SpanID, b.SpanID))
			})

			for _, inv := range api.Invocations {
				key := func(state string) []string { return []string{inv.TraceID, inv.SpanID, api_name, state} }
				writer.Write(append(key("start"), "__local_exec", us(inv.LocalExec)))
				writer.Write(append(key("start"), "__latency", us(inv.Latency)))
				for _, a := range inv.Ancestors {
					writer.Write(append(key("start"), "__ancestor__"+a, "1"))
				}
				for step, v := range inv.Visits {
					writer.Write(append(key(v.State), "__step", strconv.Itoa(step)))
					writer.Write(append(key(v.State), "__cost", us(v.Cost)))
					seen := map[string]int{}
					for _, oc := range v.Outcalls {
						writer.Write(append(key(v.State), callNodeName(oc.Callee, seen), us(oc.Latency)))
						if oc.HasOverhead {
							writer.Write(append(key(v.State), oc.Callee+"_overhead", us(oc.Overhead)))
						}
					}
				}
			}
		}
	}

	writer.Flush()
	return writer.Error()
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

func (tg *TopologyGenerator) ParseTraceFile(tf *TracesFile) error {
	traceStats := make([]TraceStats, len(tf.Traces))
	for i := range tf.Traces {
		traceStats[i] = analyzeTrace(&tf.Traces[i], tg.NetworkOverheadUs, tg.SkewOverlapUs)
		tg.skewMux.Lock()
		tg.skew.Add(traceStats[i].Skew)
		tg.skewMux.Unlock()

	}

	// After the traceStats, because one of the checks reads the roles it assigns.
	markUnusableTraces(tf.Traces)

	for i := range tf.Traces {
		t := &tf.Traces[i]
		traceStat := traceStats[i]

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

		captureStorageSites(&traceStat, span_map)
		traceStat.Ancestors = ancestorAPIs(traceStat, span_map)

		for spanid, children := range traceStat.Graph {
			span := span_map[spanid]
			children_spans := []Span{}
			for _, c := range children {
				children_spans = append(children_spans, span_map[c])
			}
			tg.Stats.AddSpan(t.TraceID, span, children_spans, traceStat)
		}

		// Parse rows for causal data
		for _, span := range t.Spans {
			if span.Skipped() || span.Dropped {
				continue
			}

			op := traceStat.APIName(span)

			tg.CausalData.Mux.Lock()
			_, ok := tg.CausalData.Rows[t.TraceID]
			if !ok {
				row := CSVRow{TraceId: t.TraceID, Cols: make(map[string]CSVCol)}
				tg.CausalData.Rows[t.TraceID] = row
			}

			col := CSVCol{Name: op, Value: span_map[span.SpanID].Duration}
			tg.CausalData.Rows[t.TraceID].Cols[op] = col
			tg.CausalData.ColNames[op] = true

			span_interval := traceStat.EffectiveSpanIntervals[span.SpanID]

			call_col := op + "_call_latency"
			tg.CausalData.Rows[t.TraceID].Cols[call_col] = CSVCol{Name: call_col, Value: span_interval.End - span_interval.Start}
			tg.CausalData.ColNames[call_col] = true

			if ov, ok := traceStat.OutcallNetworkOverheads[span.SpanID]; ok {
				ov_col := op + "_overhead"
				tg.CausalData.Rows[t.TraceID].Cols[ov_col] = CSVCol{Name: ov_col, Value: ov}
				tg.CausalData.ColNames[ov_col] = true
			}

			local_col := op + "_local_exec"
			tg.CausalData.Rows[t.TraceID].Cols[local_col] = CSVCol{Name: local_col, Value: traceStat.LocalExecs[span.SpanID]}
			tg.CausalData.ColNames[local_col] = true

			tg.CausalData.Mux.Unlock()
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
	var unreadable atomic.Int64
	ch := make(chan string)

	// Use 500 goroutines in parallel (Could increase this somehow)
	for i := 0; i < 500; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			for path := range ch {
				tf, err := ParseTraceFile(path)
				if err != nil {
					log.Printf("%s: %v", path, err)
					unreadable.Add(1)
					continue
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

	if n := unreadable.Load(); n > 0 {
		return fmt.Errorf("%d trace files in %s could not be read, each logged above", n, folder)
	}

	tg.skewMux.Lock()
	s := tg.skew
	tg.skewMux.Unlock()
	if s.Spans > 0 {
		log.Printf("clock skew: truncated %d of %d spans (%.2f%% of span time), dropped %d spans (%.2f%%), relaxed %d sibling overlaps (%.3f%% of span time)",
			s.Truncated, s.Spans, 100*float64(s.TruncatedUs)/float64(s.SpanUs),
			s.Dropped, 100*float64(s.Dropped)/float64(s.Spans),
			s.Relaxed, 100*float64(s.RelaxedUs)/float64(s.SpanUs))
	}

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
			api.Storage = api_stats.Storage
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
			generateStateCausalGraphs(&api, api_stats.OutCalls, service.Name)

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
