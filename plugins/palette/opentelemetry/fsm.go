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
	VisitCounts      map[string]int64
}

type FSM struct {
	States  map[string]*APIState   // All possible states for the API
	SStats  map[string]*StateStats // Statistics stored for a state
	Renamed map[string]string
}

func newFSM() *FSM {
	fsm := &FSM{States: make(map[string]*APIState), SStats: make(map[string]*StateStats),
		Renamed: make(map[string]string)}
	fsm.States["start"] = newAPIState("start", false) // Add a default start state
	fsm.SStats["start"] = newStateStats()
	return fsm
}

func newStateStats() *StateStats {
	return &StateStats{
		TransitionCounts: make(map[string]int64),
		IndividualCounts: make(map[string]int64),
		VisitCounts:      make(map[string]int64),
	}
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

	seen := make(map[string]bool, len(pending_children))
	for _, child := range pending_children {
		dst_stats.IndividualCounts[child]++
		if !seen[child] {
			seen[child] = true
			dst_stats.VisitCounts[child]++
		}
	}
}

func (f *FSM) AddNewState(state *APIState) {
	f.States[state.ID] = state
	f.SStats[state.ID] = newStateStats()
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
		ids := make([]string, 0, len(f.States))
		for id := range f.States {
			ids = append(ids, id)
		}

		s1ID, s2ID, targetID, found := f.findDisjointSiblingPair(ids)
		if !found {
			break
		}
		f.mergeSiblingsIntoTarget(s1ID, s2ID, targetID)
	}
}

// findDisjointSiblingPair scans for two states s1, s2 with disjoint outcall
// sets whose union already exists as a third state (target).
func (f *FSM) findDisjointSiblingPair(ids []string) (s1ID, s2ID, targetID string, found bool) {
	for i := 0; i < len(ids); i++ {
		s1, ok := f.States[ids[i]]
		if !ok {
			continue
		}
		for j := 0; j < len(ids); j++ {
			if i == j {
				continue
			}
			s2, ok := f.States[ids[j]]
			if !ok {
				continue
			}
			if s1.ID == s2.ID {
				continue
			}

			concurrentID := get_concurrent_state_id(s1.ID, s2.ID)
			if concurrentID == s1.ID || concurrentID == s2.ID {
				continue // subset relationship, not a disjoint union - not a match
			}

			if _, ok := f.States[concurrentID]; !ok {
				continue // union doesn't correspond to any existing state
			}

			return s1.ID, s2.ID, concurrentID, true
		}
	}
	return "", "", "", false
}

// mergeSiblingsIntoTarget folds s1 and s2's stats, outcalls, and transitions
// into target, then removes s1 and s2 from the FSM.
func (f *FSM) mergeSiblingsIntoTarget(s1ID, s2ID, targetID string) {
	s1 := f.States[s1ID]
	s2 := f.States[s2ID]
	target := f.States[targetID]

	s1Stats := f.SStats[s1ID]
	s2Stats := f.SStats[s2ID]
	targetStats := f.SStats[targetID]

	for outcall := range s1.ChildrenOutcalls {
		target.ChildrenOutcalls[outcall] = true
	}
	for outcall := range s2.ChildrenOutcalls {
		target.ChildrenOutcalls[outcall] = true
	}

	for outcall, count := range s1Stats.IndividualCounts {
		targetStats.IndividualCounts[outcall] += count
	}
	for outcall, count := range s2Stats.IndividualCounts {
		targetStats.IndividualCounts[outcall] += count
	}
	for outcall, count := range s1Stats.VisitCounts {
		targetStats.VisitCounts[outcall] += count
	}
	for outcall, count := range s2Stats.VisitCounts {
		targetStats.VisitCounts[outcall] += count
	}

	// transitions between s1 and s2 are internal to this merge
	// track them to avoid double-counting.
	var doubleCountedTransitions int64
	for k, v := range s1Stats.TransitionCounts {
		if k == s2.ID {
			doubleCountedTransitions += v
		} else if existing, exists := targetStats.TransitionCounts[k]; !exists {
			targetStats.TransitionCounts[k] = v
		} else {
			targetStats.TransitionCounts[k] = v + existing
		}
	}
	for k, v := range s2Stats.TransitionCounts {
		if k == s1.ID {
			doubleCountedTransitions += v
		} else if existing, exists := targetStats.TransitionCounts[k]; !exists {
			targetStats.TransitionCounts[k] = v
		} else {
			targetStats.TransitionCounts[k] = v + existing
		}
	}
	targetStats.Count += s1Stats.Count + s2Stats.Count - doubleCountedTransitions

	delete(f.States, s1ID)
	delete(f.SStats, s1ID)
	delete(f.States, s2ID)
	delete(f.SStats, s2ID)
	f.Renamed[s1ID] = target.ID
	f.Renamed[s2ID] = target.ID
	f.replace(s1ID, target.ID)
	f.replace(s2ID, target.ID)
}

// ResolveState follows the merges to the state id that survived, so an
// observation recorded before MergeDisjointSiblingStates still names a real
// state. Merges chain, and a merged state can itself later be merged again.
func (f *FSM) ResolveState(id string) string {
	for i := 0; i < len(f.Renamed)+1; i++ {
		next, ok := f.Renamed[id]
		if !ok {
			return id
		}
		id = next
	}
	return id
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
