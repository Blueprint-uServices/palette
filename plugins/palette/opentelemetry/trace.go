package opentelemetry

import (
	"encoding/json"
	"io/ioutil"
	"os"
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

// SpanRole is the part a span plays in a remote call
type SpanRole uint8

const (
	// RoleWork is a span recording work a service did
	RoleWork SpanRole = iota
	// RoleClient is the client half of a remote call whose server span is present
	RoleClient
	// RoleStrandedClient is client-shaped span but has no child at all either due to incomplete trace or server side not emitting spans
	RoleStrandedClient
	// RoleMalformed is a span that cannot be attributed to any service, because
	// its process carries no service name. Skipped like a client half, so the
	// tree closes over it rather than gaining a nameless service.
	RoleMalformed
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
	Role          SpanRole          `json:"-"`
}

// Skipped reports whether this span is excluded from modelling
func (s Span) Skipped() bool { return s.Role == RoleClient || s.Role == RoleMalformed }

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
