package opentelemetry

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"os"
	"strings"

	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

const CHILD_TYPE = "CHILD_OF"

// defaultMaxFilteredShare is the share of traces that may be filtered out before
// parsing raises an error.
const defaultMaxFilteredShare = 0.05

type Field struct {
	Key      string  `json:"key"`
	Value    string  `json:"vType"`
	VStr     string  `json:"vStr"`
	VInt64   int64   `json:"vInt64"`
	VBool    bool    `json:"vBool"`
	VFloat64 float64 `json:"vFloat64"`
	VBinary  string  `json:"vBinary"`
}

type Reference struct {
	RefType string `json:"refType"`
	TraceID string `json:"traceID"`
	SpanID  string `json:"spanID"`
}

// spanID reads a span id written as a JSON string or as a number. Jaeger writes
// strings; the Alibaba call graph conversion writes numbers.
type spanID string

func (id *spanID) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*id = spanID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("span id %s is neither a string nor a number", b)
	}
	*id = spanID(n)
	return nil
}

func (r *Reference) UnmarshalJSON(b []byte) error {
	type plain Reference
	var v struct {
		plain
		SpanID spanID `json:"spanID"` // shadows plain's
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*r = Reference(v.plain)
	r.SpanID = string(v.SpanID)
	return nil
}

type ProcInfo struct {
	ServiceName string `json:"serviceName"`
}

type Tag struct {
	Key   string `json:"key"`
	Type  string `json:"type"`
	Value any    `json:"value"`
	VType string `json:"vType"`
	VStr  string `json:"vStr"`
}

func (t Tag) Str() string {
	if s, ok := t.Value.(string); ok {
		return s
	}
	return t.VStr
}

// SpanRole is the part a span plays in a remote call
type SpanRole uint8

const (
	// RoleWork is a span recording work a service did
	RoleWork SpanRole = iota
	// RoleClient is the client half of a remote call whose server span is present
	RoleClient
	// RoleStrandedClient is client-shaped span but has no child at all either due to incomplete trace or server side not emitting spans
	RoleStrandedClient
)

type Span struct {
	TraceID       string            `json:"traceId"`
	SpanID        string            `json:"spanId"`
	OperationName string            `json:"operationName"`
	References    []Reference       `json:"references"`
	StartTime     uint64            `json:"startTime"`
	Duration      uint64            `json:"duration"`
	Process       string            `json:"processID"`
	Logs          []json.RawMessage `json:"logs"` // Logs will be unused
	Tags          []Tag             `json:"tags"`
	Role          SpanRole          `json:"-"`
	Dropped       bool              `json:"-"`
}

func (s *Span) UnmarshalJSON(b []byte) error {
	type plain Span
	var v struct {
		plain
		SpanID spanID `json:"spanId"` // shadows plain's
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = Span(v.plain)
	s.SpanID = string(v.SpanID)
	return nil
}

func (s Span) Kind() string {
	for _, t := range s.Tags {
		if t.Key == "span.kind" {
			return strings.ToLower(t.Str())
		}
	}
	return ""
}

// Skipped reports whether this span is excluded from modelling
func (s Span) Skipped() bool { return s.Role == RoleClient }

type Trace struct {
	Spans     []Span              `json:"spans"`
	TraceID   string              `json:"traceID"`
	Processes map[string]ProcInfo `json:"processes"`
	// Skipped excludes this trace from modelling considerations
	Skipped bool `json:"-"`
}

type TracesFile struct {
	Traces []Trace `json:"data"`
}

type TraceStats struct {
	EffectiveSpanIntervals  map[string]Interval
	OutcallNetworkOverheads map[string]uint64
	LocalExecs              map[string]uint64
	Storage                 map[string]topology.StorageOperation

	ProcMap map[string]string
	Graph   map[string][]string
	Skew    SkewStats

	// Ancestors maps a span to the distinct APIs above it in Graph, outermost first.
	Ancestors map[string][]string
}

func (ts TraceStats) APIName(s Span) string {
	if op, ok := ts.Storage[s.SpanID]; ok {
		return op.Site
	}
	return apiName(ts.ProcMap[s.Process], s.OperationName)
}

func ParseTraceFile(filename string) (*TracesFile, error) {
	var f TracesFile

	trace_file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer trace_file.Close()

	bytes, err := ioutil.ReadAll(trace_file)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal([]byte(bytes), &f)
	if err != nil {
		return nil, err
	}
	return &f, nil
}
