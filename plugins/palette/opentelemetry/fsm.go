package opentelemetry

import (
	"fmt"
	"slices"
	"strings"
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
	IndividualCounts map[string]int64
}

type FSM struct {
	States map[string]*APIState   // All possible states for the API
	SStats map[string]*StateStats // Statistics stored for a state
}

func newFSM() *FSM {
	fsm := &FSM{States: make(map[string]*APIState), SStats: make(map[string]*StateStats)}
	fsm.States["start"] = newAPIState("start", false) // Add a default start state
	fsm.SStats["start"] = &StateStats{TransitionCounts: make(map[string]int64), IndividualCounts: make(map[string]int64)}
	return fsm
}

func (f *FSM) UpdateStateCounts(src_state string, dst_state string, pending_children []string) {
	src_stats := f.SStats[src_state]
	dst_stats := f.SStats[dst_state]
	dst_stats.Count += 1
	if v, ok := src_stats.TransitionCounts[dst_state]; !ok {
		src_stats.TransitionCounts[dst_state] = 1
	} else {
		src_stats.TransitionCounts[dst_state] = v + 1
	}

	for _, child := range pending_children {
		if _, exists := dst_stats.IndividualCounts[child]; !exists {
			dst_stats.IndividualCounts[child] = 0
		}
		dst_stats.IndividualCounts[child]++
	}
}

func (f *FSM) AddNewState(state *APIState) {
	f.States[state.ID] = state
	f.SStats[state.ID] = &StateStats{TransitionCounts: make(map[string]int64), IndividualCounts: make(map[string]int64)}
}

func (f *FSM) visit(name string, visited map[string]bool) {
	if _, ok := visited[name]; ok {
		return
	}
	visited[name] = true
	stats := f.SStats[name]
	state := f.States[name]
	fmt.Println("Total ", name, " visits: ", stats.Count)
	if state.IsConcurrent {
		for name, count := range stats.IndividualCounts {
			fmt.Println("\t", name, ":", count)
		}
	}
	for dst_name, count := range stats.TransitionCounts {
		fmt.Println("\t", name, "->", dst_name, " : ", count)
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

func (f *FSM) replace(tbr string, replacement string) {
	for _, stat := range f.SStats {
		if v, ok := stat.TransitionCounts[tbr]; ok {
			if v2, ok2 := stat.TransitionCounts[replacement]; ok2 {
				stat.TransitionCounts[replacement] = v + v2
			} else {
				stat.TransitionCounts[replacement] = v
			}
			delete(stat.TransitionCounts, tbr)
		}
	}
}

// MergeDisjointSiblingStates unifies FSM states that represent the same
// concurrent decision point but were split apart during trace parsing,
// because topology.go's isConcurrent check only compares each span against
// the one immediately before it (e.g. "B" and "C||D" may both appear
// separately even though a real trace shows B, C, and D all overlapping).
//
// For any two states with disjoint outcall sets, if their union already
// exists as a third state (e.g. "B||C||D"), this merges both into it.
//
// Note: this does not merge a state into a superset that already contains
// it (e.g. "B" into "B||D") - that pattern is a strict subset relationship.
func (f *FSM) MergeDisjointSiblingStates() {
	for {
		merged := false

		ids := make([]string, 0, len(f.States))
		for id := range f.States {
			ids = append(ids, id)
		}

		for i := 0; i < len(ids) && !merged; i++ {
			s1, s1Exists := f.States[ids[i]]
			if !s1Exists {
				continue // already merged away earlier in this pass
			}
			for j := 0; j < len(ids); j++ {
				if i == j {
					continue
				}
				s2, s2Exists := f.States[ids[j]]
				if !s2Exists {
					continue // already merged away earlier in this pass
				}
				if s1.ID == s2.ID {
					continue
				}

				concurrent_id := get_concurrent_state_id(s1.ID, s2.ID)

				if concurrent_id == s1.ID || concurrent_id == s2.ID {
					continue
				}

				target, targetExists := f.States[concurrent_id]
				if !targetExists {
					continue
				}

				s1_stats, s1StatsExist := f.SStats[s1.ID]
				s2_stats, s2StatsExist := f.SStats[s2.ID]
				target_stats, targetStatsExist := f.SStats[concurrent_id]
				if !s1StatsExist || !s2StatsExist || !targetStatsExist ||
					s1_stats == nil || s2_stats == nil || target_stats == nil {
					continue
				}

				for outcall := range s1.ChildrenOutcalls {
					target.ChildrenOutcalls[outcall] = true
				}
				for outcall := range s2.ChildrenOutcalls {
					target.ChildrenOutcalls[outcall] = true
				}

				for outcall, count := range s1_stats.IndividualCounts {
					target_stats.IndividualCounts[outcall] += count
				}
				for outcall, count := range s2_stats.IndividualCounts {
					target_stats.IndividualCounts[outcall] += count
				}

				// transitions between s1 and s2 are internal to this merge
				// track them to avoid double-counting.
				var fix int64
				for k, v := range s1_stats.TransitionCounts {
					if k == s2.ID {
						fix += v
					} else if existing, exists := target_stats.TransitionCounts[k]; !exists {
						target_stats.TransitionCounts[k] = v
					} else {
						target_stats.TransitionCounts[k] = v + existing
					}
				}
				for k, v := range s2_stats.TransitionCounts {
					if k == s1.ID {
						fix += v
					} else if existing, exists := target_stats.TransitionCounts[k]; !exists {
						target_stats.TransitionCounts[k] = v
					} else {
						target_stats.TransitionCounts[k] = v + existing
					}
				}
				target_stats.Count += s1_stats.Count + s2_stats.Count - fix

				delete(f.States, s1.ID)
				delete(f.SStats, s1.ID)
				delete(f.States, s2.ID)
				delete(f.SStats, s2.ID)
				f.replace(s1.ID, target.ID)
				f.replace(s2.ID, target.ID)

				merged = true
				break
			}
		}

		if !merged {
			break
		}
	}
}

func get_concurrent_state_id(ids ...string) string {
	outcallSet := make(map[string]bool)
	for _, id := range ids {
		if id == "leaf" {
			continue
		}
		for _, token := range strings.Split(id, "||") {
			outcallSet[token] = true
		}
	}

	outcalls := make([]string, 0, len(outcallSet))
	for oc := range outcallSet {
		outcalls = append(outcalls, oc)
	}

	return genStateID(outcalls)
}
