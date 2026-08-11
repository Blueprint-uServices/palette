package opentelemetry

import "strings"

func buildGraph(spans []Span) map[string][]string {
	g := make(map[string][]string)
	for _, s := range spans {
		if _, ok := g[s.SpanID]; !ok {
			g[s.SpanID] = []string{}
		}
		for _, ref := range s.References {
			if ref.RefType == CHILD_TYPE {
				if v, ok := g[ref.SpanID]; !ok {
					g[ref.SpanID] = []string{s.SpanID}
				} else {
					g[ref.SpanID] = append(v, s.SpanID)
				}
			}
		}
	}
	return g
}

func sanitizeOpName(opname string) string {
	s := strings.ReplaceAll(opname, "/", "")
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, " ", "_")

	if s == "" {
		s = "Base"
	}
	return s
}

func sanitizeServiceName(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}
