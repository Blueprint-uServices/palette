package topology

// UnknownStorageOperation records a call whose datastore effect is unavailable.
const UnknownStorageOperation = "unknown"

// StorageOperation describes a datastore span without its query text or values.
type StorageOperation struct {
	Site       string            `json:"site,omitempty"`
	CallerAPI  string            `json:"caller_api,omitempty"`
	TraceSite  string            `json:"trace_site,omitempty"`
	Service    string            `json:"service"`
	Store      string            `json:"store"`
	System     string            `json:"system"`
	Collection string            `json:"collection"`
	Operation  string            `json:"operation"`
	Key        string            `json:"key"`
	Binding    string            `json:"binding"`
	Fields     map[string]string `json:"fields,omitempty"`
}
