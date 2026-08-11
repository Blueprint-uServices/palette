# Running experiments

`run_experiment.py` takes a Palette experiment from raw trace generation all the
way to published figures in one command, and records what was run so the result
is reproducible later.

---

## Setup (once per shell)

The script needs the project virtualenv (scipy, nbclient, pandas):

```bash
source /Users/limit/Documents/UdS/Uds/Thesis/python_env/palette/bin/activate
```

Then from the repo root:

```bash
cd /Users/limit/Documents/UdS/Uds/Thesis/Palette/palette
```

Everything below assumes those two lines have been run.

---

## The common case

```bash
./analysis/run_experiment.py hotelreservation
```

It prompts for notes, then runs unattended for roughly an hour. Type your notes,
press **Ctrl-D**, and walk away. Ctrl-D on an empty prompt skips the notes.

---

## Copy-paste commands

**Check the plan without running anything.** Validates config, runs preflight,
prints the stages it would execute. Takes a second.

```bash
./analysis/run_experiment.py hotelreservation --dry-run
```

**A short first run** — just the real system, no code generation. Good for
shaking out Docker/Jaeger problems before committing an hour.

```bash
./analysis/run_experiment.py hotelreservation --stages actual
```

**Full run with the note supplied up front** (no prompt, so it is safe to launch
from a script or over ssh):

```bash
./analysis/run_experiment.py hotelreservation --note "baseline after call_latency fix"
```

**Just the modes you care about.** `process` builds `topology.json` and
`causal_info.json`, so include it whenever you want a generated mode rebuilt
from fresh traces.

```bash
./analysis/run_experiment.py hotelreservation --stages actual,process,composite
```

**Override throughput** without editing the config:

```bash
./analysis/run_experiment.py hotelreservation --tput 80 --note "load sweep: 80 rps"
```

**Apollo instead:**

```bash
./analysis/run_experiment.py apollo --note "apollo baseline"
```

**Re-run only the analysis** on a run you already have. Recomputes `metrics.json`
and regenerates the figures from stored traces — seconds, not an hour. Use this
while iterating on plots.

```bash
./analysis/run_experiment.py --reanalyze hotelreservation__mmul_tput40__20260803T1247Z__a3f9c21 \
    --app hotelreservation
```

**Results repo somewhere else:**

```bash
./analysis/run_experiment.py hotelreservation --results-root /path/to/palette_results
```

---

## What a run produces

```
palette_results/Experiments/HotelReservation/
  runs/<run-id>/
    manifest.json     every flag, git sha, timings, and the fitted coefficients
    metrics.json      p50/p90/p99 per API per mode, plus KS + Wasserstein vs actual
    notes.md          your notes, pre-filled with the run's config
    figures/          the CDF plots
    logs/<stage>.log  full output of every command, for when something fails
    executed.ipynb    the notebook exactly as it ran
    topology.json     the learned topology
    causal_info.json  the fitted causal models
    traces/           raw traces (gitignored — large)
  index.csv           one row per run
```

Run ids look like `hotelreservation__mmul_tput40__20260803T1247Z__a3f9c21` —
app, config summary, UTC timestamp, palette git sha.

**`index.csv`** is the fastest way to find an old run: one row each, with the
headline numbers and the first line of your notes.

**`manifest.json`** is worth knowing about. It carries `model_summary` — the
fitted intercepts, coefficients and residuals per API. Diffing that field
between two runs shows a modelling regression immediately, without re-deriving
anything from traces.

---

## Adding a new experiment

Copy a config and edit it. No code changes.

```bash
cp analysis/experiments/hotelreservation.toml analysis/experiments/hr_sleep.toml
```

Open the copy and change what you need — for a sleep-based variant, set
`work_mech = "sleep"` in each `[stages.*]` block. Then:

```bash
./analysis/run_experiment.py hr_sleep --dry-run          # check it first
./analysis/run_experiment.py hr_sleep --note "sleep instead of mmul"
```

Same for the noise added on top of a causal sampler's prediction: it defaults
to `noise_mech = "gaussian"` in `[stages.composite]`. To generate a variant
with no noise (the causal equation's prediction is used as-is), copy the
config and set `noise_mech = "none"`:

```bash
cp analysis/experiments/hotelreservation.toml analysis/experiments/hr_no_noise.toml
# edit hr_no_noise.toml: [stages.composite] noise_mech = "none"
./analysis/run_experiment.py hr_no_noise --stages actual,process,composite \
    --note "no noise, isolating the causal equation's own accuracy"
```

`analysis/experiments/hotelreservation.toml` has a comment on every field.
The name you pass on the command line is the filename without `.toml`, and it
is also the prefix of the run id — so `hr_sleep` runs stay distinguishable from
`hotelreservation` ones even though both target the same app and publish into
the same `Experiments/HotelReservation/` folder.

---

## Notes

You are prompted at the start, so the run itself never waits on you. The text
goes into `notes.md` along with the config summary. That file is yours — edit it
afterwards while looking at the figures; nothing overwrites it.

To skip the prompt entirely, pass `--note "..."` (or `--note ""`).

---

## Troubleshooting

**`preflight failed: python not on PATH`**
`plugins/palette/gcm/script.go` invokes bare `python` to run `scripts/fit_gcm.py`.
Activating the virtualenv usually fixes it. Otherwise alias or symlink `python`
to your interpreter.

**`docker daemon not responding`**
Start Docker Desktop and retry.

**`port NNNN already in use`** (warning, not fatal)
A container from an earlier run is still up. The script tears its own
deployments down even on failure, but a stale one from an interrupted `bash`
run can linger:

```bash
docker ps                       # find it
docker stop <id> && docker rm <id>
```

**A stage failed partway through**
The run still publishes what it collected, with `"status": "failed"` in the
manifest. The failing command's full output is in `runs/<run-id>/logs/<stage>.log`.
Fix, then re-run just that stage with `--stages <name>`.

**`WARNING: zero traces collected`**
The workload ran but Jaeger returned nothing — usually the workload generator
targeted an API the deployment doesn't expose, or the service crashed. Check
`logs/<stage>.log` for the workload generator's output.

**The notebook step says `failed`**
The run itself is fine and the data is published; only the figures are missing.
`logs/notebook.log` has the error, and `executed.ipynb` shows how far it got.
Fix, then `--reanalyze` that run rather than regenerating the data.

---

## How the notebook is wired in

The orchestrator sets three environment variables and executes the notebook
headlessly:

| variable | meaning |
|---|---|
| `PALETTE_RUNS_DIR` | the `runs/` folder to read from |
| `PALETTE_RUN_ID` | which run to analyze (restricts it to one) |
| `PALETTE_FIGURE_DIR` | where to save the figures |

With none of them set the notebook behaves exactly as it always has, reading
`../Data` and writing to `../Visualizations`. Open and run it by hand whenever
you like — the orchestrator changes nothing about that.
