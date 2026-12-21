package gcm

import (
	"encoding/json"
	"log"
	"os"
	"sync"
)

const RecalParamsPath = "/palette_recal_params.json"

// LocalExecCorrection exists because the deployed composite rarely gives a static API exactly the work
// it asks for. How far off depends on how much work is asked for, so the correction is a table over
// local exec sizes.
type LocalExecCorrection struct {
	LocalExecs  []float64 `json:"local_execs"`
	Corrections []float64 `json:"corrections"`
}

var recalParams struct {
	once      sync.Once
	localExec map[string]*LocalExecCorrection
	stateCost map[string]*StateCostCorrection
}

// Without a file every correction is 0, so a composite also runs before its first recalibration.
func LoadLocalExecCorrection(api string) *LocalExecCorrection {
	loadRecalParams()
	if c, ok := recalParams.localExec[api]; ok {
		return c
	}
	return &LocalExecCorrection{}
}

func loadStateCostCorrection(key string) *StateCostCorrection {
	loadRecalParams()
	return recalParams.stateCost[key]
}

func loadRecalParams() {
	recalParams.once.Do(func() {
		path := os.Getenv("PALETTE_RECAL_PARAMS")
		if path == "" {
			path = RecalParamsPath
		}
		data, err := os.ReadFile(path)
		if err != nil {
			log.Printf("no recalibration params at %s: corrections 0", path)
			return
		}
		var f struct {
			LocalExec map[string]*LocalExecCorrection `json:"local_exec"`
			StateCost map[string]*StateCostCorrection `json:"state_cost"`
		}
		if err := json.Unmarshal(data, &f); err != nil {
			log.Fatalf("recalibration params %s: %v", path, err)
		}
		recalParams.localExec, recalParams.stateCost = f.LocalExec, f.StateCost
	})
}

func (c *LocalExecCorrection) At(localExec float64) float64 {
	n := len(c.LocalExecs)
	switch {
	case n == 0:
		return 0
	case localExec <= c.LocalExecs[0]:
		return c.Corrections[0]
	case localExec >= c.LocalExecs[n-1]:
		return c.Corrections[n-1]
	}
	i := 1
	for c.LocalExecs[i] < localExec {
		i++
	}
	fraction := (localExec - c.LocalExecs[i-1]) / (c.LocalExecs[i] - c.LocalExecs[i-1])
	return c.Corrections[i-1] + fraction*(c.Corrections[i]-c.Corrections[i-1])
}
