// Command recalibrator recalibrates the static composite it was generated with (wiring spec
// "recalibrate", plugins/palette/ir_recalibrator.go). Run from the build output:
//
//	./recalibrator/recalibrator [-rounds 5] [-python python] [-workload_cmd CMD] [-warmup 30s]
//
// -workload_cmd runs sh -c 'CMD "$@"' with the generator's arguments (-tput, -duration, one -<API> <share>
// per target) instead of the generator, in the build root, with .local.env, PALETTE_BUILD and PALETTE_WLGEN
// set. It returns once every request has completed, exits 0 if the load was generated, and leaves the
// containers alone.
//
// -warmup runs the same load for that long after each restart, before Jaeger is restarted and the round's
// window starts, so a round measures warm services.
//
// It deploys the composite (docker/), then runs rounds: 1a and 1b with no params (1b also gives the
// noise band), then rounds 2, 3, ... each with the params nudged from the round before (-from resumes
// at a later round of an earlier run), until
// recalibrate.py stop says converged or -rounds. A round copies its params into every service
// container (/palette_calibration.json, read by gcm.LoadParam at startup), restarts them, runs the
// workload, collects the traces from Jaeger and nudges (recalibrate.py nudge). The params of the
// round that came closest to the model (smallest largest |median own diff|) are written to <out>/calibration.json.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type config struct {
	Entry    string   `json:"entry"`    // entry service; its process is the Jaeger service traces are queried by
	Targets  []string `json:"targets"`  // the entry service's APIs: the workload's targets, in equal shares
	Tput     int      `json:"tput"`     // workload requests per second
	Duration string   `json:"duration"` // workload duration per round
	Rounds   int      `json:"rounds"`   // the last round to run: 1a, 1b, 2, ..., Rounds
	Alpha    float64  `json:"alpha"`    // damping of the nudge
	Limit    int      `json:"limit"`    // traces fetched from Jaeger per round
	Settle   int      `json:"settle"`   // seconds for the trace export to flush
	Windows  string   `json:"windows"`  // shared: one window, the targets in equal shares; per_target: one window per target at the full rate
	Sample   float64  `json:"sample"`   // share of requests traced (OTEL_TRACES_SAMPLER_ARG); 0 or 1 traces every request
	Workload string   `json:"workload_cmd"`
	Warmup   string   `json:"warmup"` // load run before each window, untraced in effect; empty: none
	Stat     string   `json:"stat"`   // the nudge's statistic: median (default) or quantile (recalibrate.py --stat)
}

var root, dockerDir, outDir, python string
var composeFiles []string // -f arguments for every compose call: the sampling override, when sampling

func main() {
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	here := filepath.Dir(exe)
	root = filepath.Dir(here)
	dockerDir = filepath.Join(root, "docker")
	var cfg config
	data, err := os.ReadFile(filepath.Join(here, "config.json"))
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		log.Fatal(err)
	}
	flag.IntVar(&cfg.Rounds, "rounds", cfg.Rounds, "the last round to run")
	flag.IntVar(&cfg.Tput, "tput", cfg.Tput, "workload requests per second")
	flag.StringVar(&cfg.Duration, "duration", cfg.Duration, "workload duration per round")
	flag.StringVar(&python, "python", "python", "a Python with dowhy, for recalibrate.py")
	flag.Float64Var(&cfg.Sample, "sample", cfg.Sample, "share of requests traced (OTEL_TRACES_SAMPLER_ARG); 0 or 1 traces every request")
	flag.StringVar(&cfg.Windows, "windows", cfg.Windows, "shared: one window per round, the targets in equal shares; per_target: one window per target at the full rate")
	flag.StringVar(&cfg.Workload, "workload_cmd", cfg.Workload, "a command that generates each round's load (see the package doc); empty runs the build's generator")
	flag.StringVar(&cfg.Stat, "stat", cfg.Stat, "the nudge's statistic: median or quantile (recalibrate.py --stat); empty: median")
	flag.StringVar(&cfg.Warmup, "warmup", cfg.Warmup, "load run after each restart before the round's window (e.g. 30s); empty: none")
	serviceEnv := flag.String("service_env", "", "extra environment for every service but Jaeger, KEY=VALUE,KEY=VALUE (e.g. GOGC=400,GOMAXPROCS=16): the same harness as the composite the calibration is for")
	flag.StringVar(&outDir, "out", filepath.Join(root, "recalibration"), "where rounds, books and calibration.json go")
	from := flag.Int("from", 0, "resume at this round (2, 3, ...): the rounds before it are not run again; their round dirs and params_<from>.json must be in -out")
	flag.Parse()
	windows := [][]string{cfg.Targets}
	switch cfg.Windows {
	case "", "shared":
	case "per_target":
		windows = nil
		for _, t := range cfg.Targets {
			windows = append(windows, []string{t})
		}
	default:
		log.Fatalf("windows %q: want shared or per_target", cfg.Windows)
	}
	script := filepath.Join(here, "recalibrate.py")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		log.Fatal(err)
	}

	env, err := loadEnv(filepath.Join(root, ".local.env"))
	if err != nil {
		log.Fatal(err)
	}
	if err := copyFile(filepath.Join(root, ".local.env"), filepath.Join(dockerDir, ".env")); err != nil {
		log.Fatal(err)
	}
	extra := map[string]string{}
	for _, kv := range strings.Split(*serviceEnv, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(kv), "="); ok {
			extra[k] = v
		} else if kv != "" {
			log.Fatalf("-service_env: %q is not KEY=VALUE", kv)
		}
	}
	if (cfg.Sample > 0 && cfg.Sample < 1) || len(extra) > 0 {
		must(writeServiceOverride(cfg.Sample, extra))
	}
	_, port, _ := strings.Cut(env["JAEGER_UI_BIND_ADDR"], ":")
	jaeger := "http://localhost:" + port

	// fresh containers, so no params from an earlier run are left in them
	must(compose("down"))
	// every generated system's compose project is "docker": build, so images left by another system
	// under the same names are not reused (cheap when they are this system's)
	built := time.Now()
	must(compose("build"))
	recordTiming("docker_build", "recalibrator/"+filepath.Base(outDir), built, nil)
	must(compose("up", "-d"))
	defer compose("down")
	var services []string
	jaegerCtr := ""
	out, err := composeOut("ps", "--services")
	must(err)
	for _, s := range strings.Fields(out) {
		if strings.Contains(s, "jaeger") {
			jaegerCtr = s
		} else {
			services = append(services, s)
		}
	}

	labels := []string{"1a", "1b"}
	for k := 2; k <= cfg.Rounds; k++ {
		labels = append(labels, strconv.Itoa(k))
	}
	last, rounds, converged := "", 0, false
	recalStart := time.Now()
	variant := filepath.Base(outDir) // tells runs apart when several recalibrate into one timings file
	for i, label := range labels {
		if k, err := strconv.Atoi(label); *from > 0 && (err != nil || k < *from) {
			continue // done in an earlier run
		}
		roundStart, parts := time.Now(), map[string]any{}
		lap := func(part string, since time.Time) time.Time {
			parts[part] = time.Since(since).Seconds()
			return time.Now()
		}
		dir := filepath.Join(outDir, "round_"+label)
		must(os.MkdirAll(dir, 0755))
		params := filepath.Join(outDir, "params_"+label+".json")
		if _, err := os.Stat(params); err == nil {
			for _, s := range services {
				must(compose("cp", params, s+":/palette_calibration.json"))
			}
		}
		log.Printf("round %s: %d service containers, params %v", label, len(services), fileExists(params))
		must(compose(append([]string{"restart"}, services...)...))
		t := lap("deploy", roundStart)

		wlgen := filepath.Join(root, "wlgen", "wlgen_proc", "wlgen_proc", "wlgen_proc")
		n, workload, collect := 0, 0.0, 0.0
		for _, w := range windows {
			load := func(duration string) *exec.Cmd {
				wl := []string{"-tput", strconv.Itoa(cfg.Tput), "-duration", duration}
				share, extra := 100/len(w), 100%len(w)
				for i, t := range w {
					s := share
					if i < extra {
						s++
					}
					wl = append(wl, "-"+t, strconv.Itoa(s))
				}
				cmd := exec.Command(wlgen, wl...)
				if cfg.Workload != "" {
					cmd = exec.Command("sh", append([]string{"-c", cfg.Workload + ` "$@"`, "recalibrator"}, wl...)...)
				}
				cmd.Dir, cmd.Env = root, append(os.Environ(), "PALETTE_BUILD="+root, "PALETTE_WLGEN="+wlgen)
				for k, v := range env {
					cmd.Env = append(cmd.Env, k+"="+v)
				}
				return cmd
			}
			if cfg.Warmup != "" {
				log.Printf("round %s: warming up for %s", label, cfg.Warmup)
				must(run(load(cfg.Warmup)))
				time.Sleep(time.Duration(cfg.Settle) * time.Second) // its last spans exported before Jaeger restarts
			}
			must(compose("restart", jaegerCtr)) // each window's traces in isolation, without the warm-up's
			must(waitJaeger(jaeger, 60*time.Second))
			began := time.Now()
			must(run(load(cfg.Duration)))
			workload += time.Since(began).Seconds()
			began = time.Now()
			time.Sleep(time.Duration(cfg.Settle) * time.Second)
			file := "traces.json" // recalibrate.py reads every *.json in the round
			if len(windows) > 1 {
				file = "traces_" + w[0] + ".json"
			}
			k, err := fetchTraces(jaeger, entryService(jaeger, cfg.Entry), cfg.Limit, filepath.Join(dir, file))
			must(err)
			log.Printf("round %s: %d traces (%s)", label, k, strings.Join(w, ","))
			n += k
			collect += time.Since(began).Seconds()
		}
		parts["workload"], parts["collect"], parts["traces"] = workload, collect, n
		t = time.Now()

		next := filepath.Join(outDir, "params_"+nextLabel(labels, i)+".json")
		nudge := []string{script, "nudge", dir, "--out", next, "--books", filepath.Join(outDir, "books_"+label+".json"),
			"--alpha", strconv.FormatFloat(cfg.Alpha, 'g', -1, 64)}
		if cfg.Stat != "" {
			nudge = append(nudge, "--stat", cfg.Stat)
		}
		if fileExists(params) {
			nudge = append(nudge, "--current", params)
		}
		must(run(exec.Command(python, nudge...)))
		t = lap("nudge", t)
		last, rounds = label, rounds+1
		if i < 2 {
			recordTiming("recalibration", variant+"/round_"+label, roundStart, parts)
			continue
		}
		stop := exec.Command(python, script, "stop", "--noise", filepath.Join(outDir, "round_1a"), filepath.Join(outDir, "round_1b"),
			"--rounds", filepath.Join(outDir, "round_"+labels[i-1]), dir, "--books", filepath.Join(outDir, "books_"+label+".json"))
		converged = run(stop) == nil
		lap("stop", t)
		recordTiming("recalibration", variant+"/round_"+label, roundStart, parts)
		if converged {
			log.Printf("converged after round %s", label)
			break
		}
	}
	recordTiming("recalibration", variant+"/total", recalStart, map[string]any{"rounds": rounds, "last_round": last, "converged": converged})
	best, score := bestRound(labels)
	final := filepath.Join(outDir, "params_"+best+".json")
	if !fileExists(final) { // the best round ran without params (1a or 1b): no correction
		must(os.WriteFile(filepath.Join(outDir, "calibration.json"), []byte(`{"apis": {}}`+"\n"), 0644))
		log.Printf("calibration: none (round %s, without params, came closest: end to end W1 %.0f µs)", best, score)
		return
	}
	must(copyFile(final, filepath.Join(outDir, "calibration.json")))
	log.Printf("calibration: %s (the params of round %s, the closest: end to end W1 %.0f µs; last round %s)",
		filepath.Join(outDir, "calibration.json"), best, score, last)
}

// bestRound is the round whose roots' end to end came closest to the model: the smallest largest e2e_w1 (the mean
// |quantile difference| of a root's latency and its model latency) over its roots.
func bestRound(labels []string) (string, float64) {
	best, bestScore := "", math.Inf(1)
	for _, label := range labels {
		data, err := os.ReadFile(filepath.Join(outDir, "books_"+label+".json"))
		if err != nil {
			continue
		}
		var books struct {
			APIs map[string]struct {
				E2EW1 *float64 `json:"e2e_w1"`
			} `json:"apis"`
		}
		if json.Unmarshal(data, &books) != nil {
			continue
		}
		score := 0.0
		for _, b := range books.APIs {
			if b.E2EW1 != nil {
				score = math.Max(score, *b.E2EW1)
			}
		}
		if score < bestScore {
			best, bestScore = label, score
		}
	}
	return best, bestScore
}

// nextLabel is the round the params nudged from round i are for: rounds 1a and 1b both feed round 2.
func nextLabel(labels []string, i int) string {
	if i < 2 {
		return "2"
	}
	k, _ := strconv.Atoi(labels[i])
	return strconv.Itoa(k + 1)
}

// recordTiming appends a step's duration to PALETTE_TIMINGS (palette's timing package format), with
// detail (e.g. a round's parts in seconds) when given.
func recordTiming(phase, step string, start time.Time, detail map[string]any) {
	path := os.Getenv("PALETTE_TIMINGS")
	if path == "" {
		return
	}
	host, _ := os.Hostname()
	rec := map[string]any{"phase": phase, "step": step, "seconds": time.Since(start).Seconds(),
		"start": start.UTC(), "host": host, "cpus": runtime.NumCPU()}
	if detail != nil {
		rec["detail"] = detail
	}
	line, _ := json.Marshal(rec)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Printf("timing: %v", err)
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// writeServiceOverride makes every service but Jaeger trace only a share of the requests (the root decides, the services
// downstream follow it; a sample of 0 or 1 traces every request) and gives it the extra environment.
func writeServiceOverride(sample float64, extra map[string]string) error {
	out, err := composeOut("config", "--services")
	if err != nil {
		return err
	}
	env := map[string]string{}
	if sample > 0 && sample < 1 {
		env["OTEL_TRACES_SAMPLER"], env["OTEL_TRACES_SAMPLER_ARG"] = "parentbased_traceidratio", strconv.FormatFloat(sample, 'g', -1, 64)
	}
	for k, v := range extra {
		env[k] = v
	}
	services := map[string]any{}
	for _, s := range strings.Fields(out) {
		if !strings.Contains(s, "jaeger") {
			services[s] = map[string]any{"environment": env}
		}
	}
	blob, err := json.MarshalIndent(map[string]any{"services": services}, "", "  ")
	if err != nil {
		return err
	}
	const override = "docker-compose.sample.json"
	if err := os.WriteFile(filepath.Join(dockerDir, override), blob, 0644); err != nil {
		return err
	}
	composeFiles = []string{"-f", "docker-compose.yml", "-f", override}
	log.Printf("tracing %g of requests, extra environment %v (%s)", sample, extra, override)
	return nil
}

func compose(args ...string) error {
	cmd := exec.Command("docker", append(append([]string{"compose"}, composeFiles...), args...)...)
	cmd.Dir = dockerDir
	return run(cmd)
}

func composeOut(args ...string) (string, error) {
	cmd := exec.Command("docker", append(append([]string{"compose"}, composeFiles...), args...)...)
	cmd.Dir = dockerDir
	out, err := cmd.Output()
	return string(out), err
}

func run(cmd *exec.Cmd) error {
	log.Printf("$ %s", strings.Join(cmd.Args, " "))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// waitJaeger polls until Jaeger's query API answers.
func waitJaeger(jaeger string, timeout time.Duration) error {
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(time.Second) {
		var res struct{}
		if getJSON(jaeger+"/api/services", &res) == nil {
			return nil
		}
	}
	return errors.New("jaeger did not answer at " + jaeger)
}

// entryService is the Jaeger service of the entry service's process: the one listed whose name
// contains the entry service's (unknown_service:frontend_proc for frontend_service).
func entryService(jaeger, entry string) string {
	base := strings.TrimSuffix(entry, "_service")
	var res struct {
		Data []string `json:"data"`
	}
	if getJSON(jaeger+"/api/services", &res) == nil {
		for _, s := range res.Data {
			if strings.Contains(strings.ToLower(s), strings.ToLower(base)) && !strings.Contains(s, "jaeger") {
				return s
			}
		}
	}
	return "unknown_service:" + strings.ToLower(base) + "_proc"
}

func fetchTraces(jaeger, service string, limit int, path string) (int, error) {
	q := url.Values{"service": {service}, "limit": {strconv.Itoa(limit)}}
	resp, err := http.Get(jaeger + "/api/traces?" + q.Encode())
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	var res struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return 0, fmt.Errorf("jaeger: %v", err)
	}
	if len(res.Data) == 0 {
		return 0, errors.New("jaeger returned no traces for " + service)
	}
	if len(res.Data) >= limit {
		return 0, fmt.Errorf("jaeger returned %d traces, the limit: the round may be cut short", len(res.Data))
	}
	return len(res.Data), os.WriteFile(path, body, 0644)
}

func getJSON(u string, v any) error {
	resp, err := http.Get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(v)
}

func loadEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	env := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && !strings.HasPrefix(k, "#") {
			env[k] = v
		}
	}
	return env, sc.Err()
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
