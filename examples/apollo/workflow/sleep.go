package workflow

import (
	"math"
	"math/rand"
	"time"
)

var sleepTimes = map[string]int{
	"a": 200,
	"b": 100,
	"c": 50,
	"d": 25,
}

func sleep(service string) float64 {
	time.Sleep(time.Duration(sleepTimes[service]) * time.Millisecond)
	return 0
}

func work(meanMs float64) float64 {
	const sigma = 0.3
	ms := meanMs * math.Exp(sigma*rand.NormFloat64()-sigma*sigma/2)
	time.Sleep(time.Duration(ms * float64(time.Millisecond)))
	return 0
}
