package workflowgen

import "github.com/blueprint-uservices/palette/plugins/palette/topology"

type fsmArgs struct {
	serviceArgs
	PFAStates []topology.State
}
