package toolbox_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"testing"

	"github.com/blueprint-uservices/palette/plugins/palette/toolbox"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
	"github.com/stretchr/testify/require"
)

func TestDownscaleIncrementalMatchesDownscale(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for trial := 0; trial < 40; trial++ {
		services, edges := 2+rng.Intn(40), rng.Intn(120)
		maxAPIs := []int64{0, 3, 6, 12}[trial%4]
		target := int64(1 + rng.Intn(services))
		topo := randomTopology(rng, services, edges)

		tm, err := topology.NewTopologyModifier(topo)
		require.NoError(t, err)
		want, err := toolbox.DownscaleTopology(tm, target, maxAPIs)
		require.NoError(t, err)
		tm, err = topology.NewTopologyModifier(topo)
		require.NoError(t, err)
		got, err := toolbox.DownscaleTopologyIncremental(tm, target, maxAPIs)
		require.NoError(t, err)

		wantJSON, _ := json.Marshal(want)
		gotJSON, _ := json.Marshal(got)
		require.JSONEq(t, string(wantJSON), string(gotJSON),
			"trial %d: %d services, %d edges, target %d, max APIs %d", trial, services, edges, target, maxAPIs)
	}
}

func randomTopology(rng *rand.Rand, services, edges int) *topology.Topology {
	topo := &topology.Topology{}
	var apis [][2]int // service, api
	for s := 0; s < services; s++ {
		service := topology.Service{Name: fmt.Sprintf("s%02d", s)}
		for a := 0; a <= rng.Intn(3); a++ {
			service.APIs = append(service.APIs, topology.API{Name: fmt.Sprintf("s%02d_a%d", s, a), ID: fmt.Sprintf("s%02d_a%d", s, a)})
			apis = append(apis, [2]int{s, a})
		}
		topo.Services = append(topo.Services, service)
	}
	for e := 0; e < edges; e++ {
		src, dst := apis[rng.Intn(len(apis))], apis[rng.Intn(len(apis))]
		api := &topo.Services[src[0]].APIs[src[1]]
		callee := topo.Services[dst[0]].APIs[dst[1]]
		api.Outcalls = append(api.Outcalls, topology.Outcall{Probability: 50, ServiceName: topo.Services[dst[0]].Name,
			APIName: callee.Name, ID: callee.ID})
	}
	return topo
}
