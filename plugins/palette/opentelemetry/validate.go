package opentelemetry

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
			return false
		}
	}
	return true
}
