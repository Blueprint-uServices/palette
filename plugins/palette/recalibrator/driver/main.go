// Command recalibrator learns the corrections for the static composite it was generated with. Run it
// from the build output.
//
//	./recalibrator/recalibrator [-rounds 5] [-python python] [-workload_cmd CMD] [-warmup 30s]
//
// Rounds 1a and 1b run without corrections, and their difference is the noise the stop test allows.
// Every later round runs with the corrections nudged from the round before. The corrections of the
// round closest to the model are written to <out>/recal_params.json.
//
// -workload_cmd replaces the generated workload with sh -c 'CMD "$@"', given the generator's arguments
// (-tput, -duration, one -<API> <share> per target), in the build root with .local.env, PALETTE_BUILD
// and PALETTE_WLGEN set. It must return once every request has completed and leave the containers alone.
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
	"strconv"
	"strings"
	"time"
)

type config struct {
	Entry         string   `json:"entry"`
	Targets       []string `json:"targets"`
	Tput          int      `json:"tput"`
	Duration      string   `json:"duration"`
	Rounds        int      `json:"rounds"`
	Alpha         float64  `json:"alpha"`
	TraceLimit    int      `json:"trace_limit"`
	SettleSeconds int      `json:"settle_seconds"`
	Load          string   `json:"load"`
	TraceShare    float64  `json:"trace_share"`
	Workload      string   `json:"workload_cmd"`
	Warmup        string   `json:"warmup"`
	Stat          string   `json:"stat"`
}

var root, dockerDir, outDir, python string
var composeFiles []string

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
	flag.Float64Var(&cfg.TraceShare, "trace_share", cfg.TraceShare, "share of requests traced (OTEL_TRACES_SAMPLER_ARG); 0 or 1 traces every request")
	flag.StringVar(&cfg.Load, "load", cfg.Load, "shared: one load per round with the targets in equal shares; per_target: one load per target at the full rate")
	flag.StringVar(&cfg.Workload, "workload_cmd", cfg.Workload, "a command that generates each round's load (see the package doc); empty runs the build's generator")
	flag.StringVar(&cfg.Stat, "stat", cfg.Stat, "the nudge's statistic: median or quantile (recalibrate.py --stat); empty: median")
	flag.StringVar(&cfg.Warmup, "warmup", cfg.Warmup, "load run after each restart before the round's measured load, so a round measures warm services (e.g. 30s); empty: none")
	serviceEnv := flag.String("service_env", "", "extra environment for every service but Jaeger, KEY=VALUE,KEY=VALUE (e.g. GOGC=400,GOMAXPROCS=16): the same harness as the composite the corrections are for")
	flag.StringVar(&outDir, "out", filepath.Join(root, "recalibration"), "where rounds, books and recal_params.json go")
	from := flag.Int("from", 0, "resume at this round (2, 3, ...): the rounds before it are not run again; their round dirs and params_<from>.json must be in -out")
	flag.Parse()
	loads := [][]string{cfg.Targets}
	switch cfg.Load {
	case "", "shared":
	case "per_target":
		loads = nil
		for _, t := range cfg.Targets {
			loads = append(loads, []string{t})
		}
	default:
		log.Fatalf("unsupported load option %q", cfg.Load)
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
	if (cfg.TraceShare > 0 && cfg.TraceShare < 1) || len(extra) > 0 {
		must(writeServiceOverride(cfg.TraceShare, extra))
	}
	_, port, _ := strings.Cut(env["JAEGER_UI_BIND_ADDR"], ":")
	jaeger := "http://localhost:" + port

	// fresh containers, so no corrections from an earlier run are left in them
	must(compose("down"))
	// every generated system's compose project is "docker", so build rather than reuse another
	// system's images of the same name
	must(compose("build"))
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
	last := ""
	for i, label := range labels {
		if k, err := strconv.Atoi(label); *from > 0 && (err != nil || k < *from) {
			continue // done in an earlier run
		}
		dir := filepath.Join(outDir, "round_"+label)
		must(os.MkdirAll(dir, 0755))
		params := filepath.Join(outDir, "params_"+label+".json")
		if _, err := os.Stat(params); err == nil {
			for _, s := range services {
				must(compose("cp", params, s+":/palette_recal_params.json"))
			}
		}
		log.Printf("round %s: %d service containers, corrections %v", label, len(services), fileExists(params))
		must(compose(append([]string{"restart"}, services...)...))

		wlgen := filepath.Join(root, "wlgen", "wlgen_proc", "wlgen_proc", "wlgen_proc")
		n := 0
		for _, w := range loads {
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
				time.Sleep(time.Duration(cfg.SettleSeconds) * time.Second) // its last spans exported before Jaeger restarts
			}
			must(compose("restart", jaegerCtr)) // each load's traces in isolation, without the warm-up's
			must(waitJaeger(jaeger, 60*time.Second))
			must(run(load(cfg.Duration)))
			time.Sleep(time.Duration(cfg.SettleSeconds) * time.Second)
			file := "traces.json" // recalibrate.py reads every *.json in the round
			if len(loads) > 1 {
				file = "traces_" + w[0] + ".json"
			}
			k, err := fetchTraces(jaeger, entryService(jaeger, cfg.Entry), cfg.TraceLimit, filepath.Join(dir, file))
			must(err)
			log.Printf("round %s: %d traces (%s)", label, k, strings.Join(w, ","))
			n += k
		}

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
		last = label
		if i < 2 {
			continue
		}
		stop := exec.Command(python, script, "stop", "--noise", filepath.Join(outDir, "round_1a"), filepath.Join(outDir, "round_1b"),
			"--rounds", filepath.Join(outDir, "round_"+labels[i-1]), dir, "--books", filepath.Join(outDir, "books_"+label+".json"))
		if run(stop) == nil {
			log.Printf("converged after round %s", label)
			break
		}
	}
	best, score := bestRound(labels)
	final := filepath.Join(outDir, "params_"+best+".json")
	result := filepath.Join(outDir, "recal_params.json")
	if !fileExists(final) { // a round without corrections came closest
		must(os.WriteFile(result, []byte(`{"local_exec": {}}`+"\n"), 0644))
		log.Printf("no corrections: round %s, without any, came closest (end to end W1 %.0f µs)", best, score)
		return
	}
	must(copyFile(final, result))
	log.Printf("%s: the corrections of round %s, the closest (end to end W1 %.0f µs; last round %s)", result, best, score, last)
}

// bestRound judges a round by its worst root, so no entry API is traded off for another.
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

// rounds 1a and 1b both feed round 2
func nextLabel(labels []string, i int) string {
	if i < 2 {
		return "2"
	}
	k, _ := strconv.Atoi(labels[i])
	return strconv.Itoa(k + 1)
}

// The root decides whether a request is traced and the services downstream follow it, so a trace is
// never missing spans.
func writeServiceOverride(traceShare float64, extra map[string]string) error {
	out, err := composeOut("config", "--services")
	if err != nil {
		return err
	}
	env := map[string]string{}
	if traceShare > 0 && traceShare < 1 {
		env["OTEL_TRACES_SAMPLER"], env["OTEL_TRACES_SAMPLER_ARG"] = "parentbased_traceidratio", strconv.FormatFloat(traceShare, 'g', -1, 64)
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
	log.Printf("tracing %g of requests, extra environment %v (%s)", traceShare, extra, override)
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

func waitJaeger(jaeger string, timeout time.Duration) error {
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(time.Second) {
		var res struct{}
		if getJSON(jaeger+"/api/services", &res) == nil {
			return nil
		}
	}
	return errors.New("jaeger did not answer at " + jaeger)
}

// Jaeger knows a process by a name like unknown_service:frontend_proc, not by the entry service's name.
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

func fetchTraces(jaeger, service string, traceLimit int, path string) (int, error) {
	q := url.Values{"service": {service}, "limit": {strconv.Itoa(traceLimit)}}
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
	if len(res.Data) >= traceLimit {
		return 0, fmt.Errorf("jaeger returned %d traces, the trace limit, so the round may be cut short", len(res.Data))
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
