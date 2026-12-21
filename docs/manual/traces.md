# Traces

Palette learns everything about your system from its traces. This page says what the traces must contain and how to collect them.

## What the Traces Must Contain

 * **Jaeger's JSON format**, as Jaeger's query API and its UI's download button produce it. Each file holds a `data` list of traces, and each trace holds its `spans` and `processes`.
 * **Every service instrumented.** Each service records a server span for every request it handles, and a client span, tagged `span.kind=client`, for every call it makes.
 * **Whole requests.** Each trace should hold every span of its request. Palette needs every request's full path through the system to learn how the services call each other.

## Collect Traces From Jaeger

Run your system under the load you want the composite to reproduce, with tracing on for every request. Then fetch the traces from Jaeger's query API, naming the service that receives your requests:

```bash
curl -s "http://<jaeger host>:16686/api/traces?service=<entry service>&limit=<number of traces>" -o <trace folder>/traces.json
```

Put all trace files of one system in one folder. Palette reads every `.json` file in it, including those in subfolders. To read from several folders, give `process` a comma-separated list.

## Following the Quickstart

If you are following the quickstart, these are the steps around this one.

 * Previous step: [Creating a Wiring Module](wiring.md)
 * Next step: [Processing Traces](process.md)

## Further Reading

 * [Trace Filtering](trace_filtering.md) (TODO): which traces `process` leaves out, and what to do when it stops because too many are incomplete.
