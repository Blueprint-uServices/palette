package opentelemetry

import (
	"encoding/json"
	"io/ioutil"
	"os"
	"strings"
)

const CHILD_TYPE = "CHILD_OF"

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

type traceAnalysis struct {
	// ProcMap maps a process id to the service that runs it
	ProcMap map[string]string
	// Graph maps each span to its children
	Graph map[string][]string
	// CallLatency maps a span to how long its caller waited for it
	CallLatency map[string]uint64
	// Overhead maps how much longer a caller span waited for than the span itself took
	Overhead map[string]uint64
}

// maxIncompleteShare is the share of incomplete traces from the overall dataset before parsing raises an error
// TODO: make this a user configurable option
const maxIncompleteShare = 0.05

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
