package benchmark

import (
	"cmp"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/blueprint-uservices/palette/runtime/mmul"
	"golang.org/x/exp/slices"
)

const ITERATIONS = 10

type Config struct {
	M int
	N int
	K int
}

type Value struct {
	C        *Config
	ExecTime float64
}

type Benchmark struct {
	Filename string
	Values   []Value
}

func NewBenchmark(filename string) (*Benchmark, error) {
	b := &Benchmark{Filename: filename}
	err := b.load_bench()
	slices.SortFunc(b.Values, func(v1, v2 Value) int {
		return cmp.Compare(v1.ExecTime, v2.ExecTime)
	})
	return b, err
}

func (b *Benchmark) FindMatchingConfigs(exec_time float64) []*Config {
	var configs []*Config
	target := exec_time
	low_end := b.Values[0].ExecTime
	// If you are lower than the low end then you will not find any config with a lower value
	for target > low_end {
		// Find the largest configuration that is smaller than the target time
		for i := len(b.Values) - 1; i >= 0; i-- {
			if target > b.Values[i].ExecTime {
				configs = append(configs, b.Values[i].C)
				target = target - b.Values[i].ExecTime
				break
			}
		}
	}
	return configs
}

func (b *Benchmark) load_bench() error {
	if _, err := os.Stat(b.Filename); err == nil {
		return b.read_from_file(b.Filename)
	} else {
		b.generate_bench()
		return b.write_to_file(b.Filename)
	}
}

func (b *Benchmark) generate_bench() {
	values := []int{16, 32, 64, 128, 256, 512, 1024}

	for _, m := range values {
		for _, n := range values {
			for _, k := range values {
				config := &Config{M: m, N: n, K: k}
				start := time.Now()
				for i := 0; i < ITERATIONS; i = i + 1 {
					mmul.MatrixMultiply(m, n, k)
				}
				end := time.Now()
				dur := end.Sub(start)
				exec_time := float64(dur.Nanoseconds()) / ITERATIONS
				exec_time = exec_time / 1e6 // Convert to milliseconds as that is probably the correct unit to save target values
				val := Value{C: config, ExecTime: exec_time}
				b.Values = append(b.Values, val)
			}
		}
	}
}

// Assumes that the filename exists
func (b *Benchmark) read_from_file(filename string) error {
	f, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer f.Close()
	reader := csv.NewReader(f)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if len(record) != 4 {
			return errors.New("Record in benchmark file was not of the right length")
		}
		vals := make([]int64, 3)
		for i := 0; i < 3; i++ {
			v, err := strconv.ParseInt(record[i], 10, 64)
			if err != nil {
				return err
			}
			vals[i] = v
		}
		target, err := strconv.ParseFloat(record[3], 64)
		if err != nil {
			return err
		}
		config := &Config{M: int(vals[0]), N: int(vals[1]), K: int(vals[2])}
		v := Value{C: config, ExecTime: target}
		b.Values = append(b.Values, v)
	}
	return nil
}

func (b *Benchmark) write_to_file(filename string) error {
	f, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer f.Close()
	var records [][]string
	for _, v := range b.Values {
		var record []string
		c := v.C

		record = append(record, strconv.Itoa(c.M))
		record = append(record, strconv.Itoa(c.N))
		record = append(record, strconv.Itoa(c.K))
		record = append(record, strconv.FormatFloat(v.ExecTime, 'f', 3, 64))

		records = append(records, record)
	}

	w := csv.NewWriter(f)

	for _, record := range records {
		if err := w.Write(record); err != nil {
			return err
		}
	}

	w.Flush()

	return w.Error()
}
