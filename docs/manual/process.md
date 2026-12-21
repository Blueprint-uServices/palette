# Processing Traces

The `process` spec reads your system's traces and learns a model of it. It works out which services and APIs your system has and how they call each other, which it writes as the topology. It then learns how long each API takes, both its own work and its waits on the calls it makes, which it writes as the model. `composite` later generates your benchmark from these two files.

## Run It

From your wiring module's folder:

```bash
go run . -w process -o build -trace_dirs <trace folder>
```

To re-run `process`, delete the `build` folder first, since a spec stops with an error when its output folder already exists.

Learning the model runs a Python script, so `python` on your `PATH` must be the one with `dowhy` (see [Requirements](requirements.md)). It can take a few minutes for a large system.

## Knobs

| Flag | Default | What it decides |
|---|---|---|
| `-trace_dirs` | none | The folders of trace files to read, comma-separated |
| `-max_filtered_share` | `0.05` | The largest share of traces that may be left out as incomplete before `process` stops |
| `-topo_file` | `topology.json` | Where the topology is written |
| `-model_file` | `causal_info.json` | Where the model is written |

**`-max_filtered_share`**: raise it only if you know your traces are incomplete, and check `trace_filter.json` to see which were left out. See [Trace Filtering](trace_filtering.md) (TODO).

## Files It Writes

All files are written to your wiring module's folder.

 * `topology.json`, the topology: the services, their APIs and the calls between them.
 * `causal_info.json`, the model: how long each API takes.
 * `trace_filter.json`, the ids of the traces that were left out.
 * `causal_data.csv` and the `latencies` folder, the timings read from the traces. `process` uses them to learn the model, and you do not need them afterwards.

## Following the Quickstart

If you are following the quickstart, these are the steps around this one.

 * Previous step: [Traces](traces.md)
 * Next step: [Generating a Composite](composite.md)

## Further Reading

 * [Trace Filtering](trace_filtering.md) (TODO): which traces `process` leaves out, and what to do when it stops because too many are incomplete.
 * [Model Knobs](model_knobs.md) (TODO): the choices the template makes when learning the model, such as the latent class, and when to change them.
