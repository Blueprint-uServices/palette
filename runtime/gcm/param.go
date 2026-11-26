package gcm

import (
	"encoding/json"
	"log"
	"os"
	"sync"
)

// CalibrationPath is where static mode reads its recalibration params at startup; PALETTE_CALIBRATION overrides it.
const CalibrationPath = "/palette_calibration.json"

// Param is an API's recalibration param: the work it adds to its own part, as a function of
// that own part (µs), given at Points (ascending) and interpolated linearly, flat past either end.
type Param struct {
	Points []float64 `json:"points"`
	Adjust []float64 `json:"adjust"`
}

var params struct {
	once sync.Once
	apis map[string]*Param
}

// LoadParam is an API's param from the calibration file, read once per process. No file or no
// entry: 0 everywhere.
func LoadParam(api string) *Param {
	params.once.Do(func() {
		path := os.Getenv("PALETTE_CALIBRATION")
		if path == "" {
			path = CalibrationPath
		}
		data, err := os.ReadFile(path)
		if err != nil {
			log.Printf("no calibration at %s: params 0", path)
			return
		}
		var f struct {
			APIs map[string]*Param `json:"apis"`
		}
		if err := json.Unmarshal(data, &f); err != nil {
			log.Fatalf("calibration %s: %v", path, err)
		}
		params.apis = f.APIs
	})
	if p, ok := params.apis[api]; ok {
		return p
	}
	return &Param{}
}

// At is the param for an own part of x.
func (p *Param) At(x float64) float64 {
	n := len(p.Points)
	switch {
	case n == 0:
		return 0
	case x <= p.Points[0]:
		return p.Adjust[0]
	case x >= p.Points[n-1]:
		return p.Adjust[n-1]
	}
	i := 1
	for p.Points[i] < x {
		i++
	}
	f := (x - p.Points[i-1]) / (p.Points[i] - p.Points[i-1])
	return p.Adjust[i-1] + f*(p.Adjust[i]-p.Adjust[i-1])
}
