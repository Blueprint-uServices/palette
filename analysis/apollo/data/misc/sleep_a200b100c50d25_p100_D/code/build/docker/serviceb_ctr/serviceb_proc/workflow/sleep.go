package workflow

import (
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
