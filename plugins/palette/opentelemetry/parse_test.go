package opentelemetry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file that does not decode is reported, not dereferenced: a failed decode
// used to leave a nil TracesFile that crashed the parse.
func TestParseTracesReportsUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	good, err := os.ReadFile("testdata/storage/dummy.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "good.json"), good, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`{"data":[{"traceID":"t","spans":[`), 0644); err != nil {
		t.Fatal(err)
	}

	err = NewTopologyGenerator().ParseTraces(dir)
	if err == nil || !strings.Contains(err.Error(), "1 trace files") {
		t.Fatalf("got %v, want an error counting the one unreadable file", err)
	}
}

// The Alibaba call graph conversion writes span ids as numbers.
func TestParseTraceFileNumericSpanIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "numeric.json")
	trace := `{"data":[{"traceID":"t","processes":{"p0":{"serviceName":"s"}},"spans":[
		{"spanID":7,"operationName":"root","processID":"p0","startTime":1,"duration":5,"references":[]},
		{"spanID":8,"operationName":"child","processID":"p0","startTime":2,"duration":1,"references":[{"refType":"CHILD_OF","traceID":"t","spanID":7}]}]}]}`
	if err := os.WriteFile(path, []byte(trace), 0644); err != nil {
		t.Fatal(err)
	}

	f, err := ParseTraceFile(path)
	if err != nil {
		t.Fatal(err)
	}
	spans := f.Traces[0].Spans
	if spans[0].SpanID != "7" || spans[1].SpanID != "8" || spans[1].References[0].SpanID != "7" {
		t.Fatalf("got ids %q, %q and reference %q, want 7, 8 and 7", spans[0].SpanID, spans[1].SpanID, spans[1].References[0].SpanID)
	}
	if spans[1].OperationName != "child" || spans[1].Duration != 1 || spans[1].References[0].RefType != "CHILD_OF" {
		t.Fatalf("other fields lost: %+v", spans[1])
	}
}
