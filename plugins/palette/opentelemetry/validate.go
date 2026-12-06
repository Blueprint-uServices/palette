package opentelemetry

import (
	"cmp"
	"slices"
)

func markUnusableTraces(traces []Trace) {
	ops := networkCallOps(traces)

	for i := range traces {
		if !validateTrace(&traces[i], ops) {
			traces[i].Skipped = true
		}
	}
}

// networkCallOps collects the operations seen acting as the client half of a
// remote call anywhere in a file.
func networkCallOps(traces []Trace) map[string]bool {
	ops := make(map[string]bool)
	for _, t := range traces {
		for _, s := range t.Spans {
			if s.Role == RoleClient {
				ops[s.OperationName] = true
			}
		}
	}
	return ops
}

func validateTrace(t *Trace, networkCallOps map[string]bool) bool {
	present := make(map[string]bool, len(t.Spans))
	for _, s := range t.Spans {
		present[s.SpanID] = true
	}

	for _, s := range t.Spans {
		for _, ref := range s.References {
			if ref.RefType == CHILD_TYPE && !present[ref.SpanID] {
				return false
			}
		}
		if s.Role == RoleStrandedClient && networkCallOps[s.OperationName] {
			if _, datastore := storageOperation(s, "client"); !datastore {
				return false
			}
		}
	}
	return true
}

// SkewStats counts what correctClockSkew changed.
type SkewStats struct {
	Spans       int64
	SpanUs      uint64
	Truncated   int64
	TruncatedUs uint64
	Dropped     int64
	Relaxed     int64
	RelaxedUs   uint64
}

func (s *SkewStats) Add(o SkewStats) {
	s.Spans += o.Spans
	s.SpanUs += o.SpanUs
	s.Truncated += o.Truncated
	s.TruncatedUs += o.TruncatedUs
	s.Dropped += o.Dropped
	s.Relaxed += o.Relaxed
	s.RelaxedUs += o.RelaxedUs
}

func spanEnd(s *Span) uint64 { return s.StartTime + s.Duration }

func correctClockSkew(t *Trace, overlapUs uint64) SkewStats {
	var st SkewStats
	idx := make(map[string]int, len(t.Spans))
	for i := range t.Spans {
		idx[t.Spans[i].SpanID] = i
		st.Spans++
		st.SpanUs += t.Spans[i].Duration
	}

	children := make(map[string][]int)
	var roots []int
	for i := range t.Spans {
		if p, ok := childOfParent(t.Spans[i]); ok {
			if _, present := idx[p]; present {
				children[p] = append(children[p], i)
				continue
			}
		}
		roots = append(roots, i)
	}

	var drop func(i int)
	drop = func(i int) {
		if t.Spans[i].Dropped {
			return
		}
		t.Spans[i].Dropped = true
		st.Dropped++
		for _, k := range children[t.Spans[i].SpanID] {
			drop(k)
		}
	}

	var visit func(p int)
	visit = func(p int) {
		ps, pe := t.Spans[p].StartTime, spanEnd(&t.Spans[p])
		children := children[t.Spans[p].SpanID]
		var keep []int
		for _, k := range children {
			c := &t.Spans[k]
			cs, ce := c.StartTime, spanEnd(c)
			ns, ne := max(cs, ps), min(ce, pe)
			// No overlap with the parent. A zero-length child inside the window stays.
			if ns > ne || (ns == ne && cs != ce) {
				drop(k)
				continue
			}
			// Truncate to the parent's window.
			if ns != cs || ne != ce {
				st.Truncated++
				st.TruncatedUs += (ce - cs) - (ne - ns)
				c.StartTime, c.Duration = ns, ne-ns
			}
			keep = append(keep, k)
		}
		// A client span whose server half was dropped is a call that did not happen
		// in the parent's window: drop it with its callee, or it becomes a stranded client.
		if len(children) > 0 && len(keep) == 0 && t.Spans[p].Kind() == "client" {
			drop(p)
			return
		}
		n, us := relaxOverlaps(t.Spans, keep, overlapUs)
		st.Relaxed += n
		st.RelaxedUs += us
		for _, k := range keep {
			visit(k)
		}
	}
	for _, r := range roots {
		visit(r)
	}
	return st
}

func relaxOverlaps(spans []Span, sibs []int, overlapUs uint64) (int64, uint64) {
	if overlapUs == 0 || len(sibs) < 2 {
		return 0, 0
	}
	slices.SortFunc(sibs, func(a, b int) int { return cmp.Compare(spans[a].StartTime, spans[b].StartTime) })

	var n int64
	var us uint64
	groupEnd := spanEnd(&spans[sibs[0]])
	for j := 1; j < len(sibs); j++ {
		b := &spans[sibs[j]]
		bs, be := b.StartTime, spanEnd(b)
		if bs < groupEnd && groupEnd-bs < overlapUs && be > groupEnd &&
			!siblingEventIn(spans, sibs, j, bs, groupEnd) {
			us += groupEnd - bs
			b.StartTime, b.Duration = groupEnd, be-groupEnd
			n++
		}
		groupEnd = max(groupEnd, spanEnd(b))
	}
	return n, us
}

// siblingEventIn reports whether a sibling other than sibs[j] starts in [lo, hi) or ends in (lo, hi).
func siblingEventIn(spans []Span, sibs []int, j int, lo, hi uint64) bool {
	for k, i := range sibs {
		if k == j {
			continue
		}
		s, e := spans[i].StartTime, spanEnd(&spans[i])
		if (s >= lo && s < hi) || (e > lo && e < hi) {
			return true
		}
	}
	return false
}
