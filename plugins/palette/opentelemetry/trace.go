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

// Field is retained for decoding span attributes; nothing decodes them yet.


type ProcInfo struct {
	ServiceName string `json:"serviceName"`
}

type Span struct {
	TraceID       string      `json:"traceId"`
	SpanID        string      `json:"spanId"`
	OperationName string      `json:"operationName"`
	References    []Reference `json:"references"`
	StartTime     uint64      `json:"startTime"`
	Duration      uint64      `json:"duration"`
	Process       string      `json:"processID"`

	// Logs are not used when building a topology, and their shape varies by
	// tracing backend - Jaeger writes a log timestamp as a number, others as a
	// string. Decoding them into a typed struct made an entire trace file fail
	// to parse when the type did not match, so they are kept undecoded.
	Logs []json.RawMessage `json:"logs"`
}

type Trace struct {
	Spans     []Span              `json:"spans"`
	TraceID   string              `json:"traceID"`
	Processes map[string]ProcInfo `json:"processes"`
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
