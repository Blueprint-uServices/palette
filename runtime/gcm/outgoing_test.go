package gcm

import (
	"maps"
	"testing"
)

func TestOutgoingKeepsWhatCalleesRead(t *testing.T) {
	root, caller := NewCausalBaggage(), NewCausalBaggage()
	root.Set(selfKey, 7)
	root.Set(slowKey, 1)
	EnterRequest(root, caller, 11)
	EnterLevel(root, caller, 0)
	caller.Set("s_unknown_service:serviceb_proc_a_ServiceBServer_NoDep__cost", 100)
	caller.Set("exec", 5)

	full, trimmed := NewCausalBaggage(), NewCausalBaggage()
	EnterRequest(caller, full, 13)
	EnterLevel(caller, full, 0)
	in := &CausalBaggage{Context: Outgoing(caller)}
	EnterRequest(in, trimmed, 13)
	EnterLevel(in, trimmed, 0)

	if !maps.Equal(full.Context, trimmed.Context) {
		t.Fatalf("callee from Outgoing %v, from the whole baggage %v", trimmed.Context, full.Context)
	}
	if _, ok := in.Context["exec"]; ok {
		t.Fatalf("Outgoing sent a key callees do not read: %v", in.Context)
	}
}
