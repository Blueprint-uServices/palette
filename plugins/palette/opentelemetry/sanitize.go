package opentelemetry

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// SanitizeStats counts what SanitizeTraces left out.
type SanitizeStats struct {
	Traces, TracesKept int
	Spans, SpansKept   int
}

// SanitizeTraces writes every trace file under inDir (walked as ParseTraces walks it) to the same
// path under outDir, as the topology sees it: each trace
// through analyzeTrace (clock skew corrected: children outside their parent's window dropped with
// their subtree, partly outside truncated, sibling overlaps relaxed) and markUnusableTraces
// (traces with a missing CHILD_OF parent or a stranded client left out), then only the entry's
// CHILD_OF tree kept: a span reached only by FOLLOWS_FROM is not part of the request. The output
// is Jaeger's own JSON, with the corrected start times and durations, so any trace reader can
// compare against what the model was learned from.
func SanitizeTraces(inDir, outDir string, skewOverlapUs uint64) (SanitizeStats, error) {
	var st SanitizeStats
	var files []string // every .json under inDir, as ParseTraces walks it
	err := filepath.WalkDir(inDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(d.Name()) == ".json" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return st, err
	}
	for _, path := range files {
		tf, err := ParseTraceFile(path)
		if err != nil {
			return st, fmt.Errorf("%s: %w", path, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return st, err
		}
		var raw struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return st, fmt.Errorf("%s: %w", path, err)
		}
		for i := range tf.Traces {
			analyzeTrace(&tf.Traces[i], 0, skewOverlapUs)
		}
		markUnusableTraces(tf.Traces)

		out := []map[string]any{} // a file whose traces are all left out stays a valid trace file
		for i, t := range tf.Traces {
			st.Traces++
			st.Spans += len(t.Spans)
			if t.Skipped {
				continue
			}
			keep := entryTree(t)
			rawSpans, _ := raw.Data[i]["spans"].([]any)
			var spans []any
			for j, s := range t.Spans {
				if !keep[s.SpanID] {
					continue
				}
				rs := rawSpans[j].(map[string]any)
				rs["startTime"], rs["duration"] = s.StartTime, s.Duration // as corrected
				spans = append(spans, rs)
			}
			raw.Data[i]["spans"] = spans
			out = append(out, raw.Data[i])
			st.TracesKept++
			st.SpansKept += len(spans)
		}
		enc, err := json.Marshal(map[string]any{"data": out})
		if err != nil {
			return st, err
		}
		rel, err := filepath.Rel(inDir, path)
		if err != nil {
			return st, err
		}
		dst := filepath.Join(outDir, rel) // the same layout as inDir
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return st, err
		}
		if err := os.WriteFile(dst, enc, 0644); err != nil {
			return st, err
		}
	}
	return st, nil
}

// entryTree is the set of spans of t's request: from its earliest span without a CHILD_OF parent,
// down CHILD_OF links, leaving out spans correctClockSkew dropped.
func entryTree(t Trace) map[string]bool {
	kids := make(map[string][]Span)
	var root *Span
	for i := range t.Spans {
		s := &t.Spans[i]
		if p, ok := childOfParent(*s); ok {
			kids[p] = append(kids[p], *s)
		} else if len(s.References) == 0 && (root == nil || s.StartTime < root.StartTime) {
			root = s
		}
	}
	keep := map[string]bool{}
	if root == nil || root.Dropped {
		return keep
	}
	var walk func(s Span)
	walk = func(s Span) {
		keep[s.SpanID] = true
		for _, c := range kids[s.SpanID] {
			if !c.Dropped {
				walk(c)
			}
		}
	}
	walk(*root)
	return keep
}

// String is a one-line summary.
func (st SanitizeStats) String() string {
	return strings.TrimSpace(fmt.Sprintf("traces kept %d of %d (%.1f%%), spans kept %d of %d (%.1f%%)",
		st.TracesKept, st.Traces, 100*float64(st.TracesKept)/float64(max(st.Traces, 1)),
		st.SpansKept, st.Spans, 100*float64(st.SpansKept)/float64(max(st.Spans, 1))))
}
