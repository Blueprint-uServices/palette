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

func (f *FSM) EnforceHappenedBeforeRelationship() {
	// Look at all pairs of states
	for _, s1 := range f.States {
		for _, s2 := range f.States {
			if s1.ID == s2.ID {
				continue
			}
			concurrent_id := get_concurrent_state_id(s1.ID, s2.ID)
			if state, ok := f.States[concurrent_id]; ok {
				// Merge the individual nodes with each other and big node
				for outcall, _ := range s1.ChildrenOutcalls {
					state.ChildrenOutcalls[outcall] = true
				}
				for outcall, _ := range s2.ChildrenOutcalls {
					state.ChildrenOutcalls[outcall] = true
				}

				stats := f.SStats[concurrent_id]
				s1_stats := f.SStats[s1.ID]
				s2_stats := f.SStats[s2.ID]
				stats.IndividualCounts[s1.ID] = stats.Count + s1_stats.Count
				stats.IndividualCounts[s2.ID] = stats.Count + s2_stats.Count
				var fix int64
				for k, v := range s1_stats.TransitionCounts {
					if k == s2.ID {
						fix += v
					} else {
						if big_v, ok := stats.TransitionCounts[k]; !ok {
							stats.TransitionCounts[k] = v
						} else {
							stats.TransitionCounts[k] = v + big_v
						}
					}
				}
				for k, v := range s2_stats.TransitionCounts {
					if k == s1.ID {
						fix += v
					} else {
						if big_v, ok := stats.TransitionCounts[k]; !ok {
							stats.TransitionCounts[k] = v
						} else {
							stats.TransitionCounts[k] = v + big_v
						}
					}
				}
				stats.Count += s1_stats.Count + s2_stats.Count - fix

				delete(f.States, s1.ID)
				delete(f.SStats, s1.ID)
				delete(f.States, s2.ID)
				delete(f.SStats, s2.ID)
				f.replace(s1.ID, state.ID)
				f.replace(s2.ID, state.ID)
			}
		}
	}
}

func get_concurrent_state_id(ids ...string) string {
	slices.Sort[[]string](ids)
	return strings.Join(ids, "||")
}
