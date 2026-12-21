# Generating a Composite

The `composite` spec generates your benchmark, the composite, from the topology and the model that `process` wrote. It generates one service for each service in the topology, with the same APIs and the same calls between them. Each API waits as long as the model says the original API took, so requests through the composite take as long as they did in your system.

## Run It

From your wiring module's folder, naming the service your requests enter the system through:

```bash
go run . -w composite -o <output folder> -entry_service <entry service>
```

The output folder must not exist yet. To re-run `composite`, delete it first.

## Knobs

| Flag | Default | What it decides |
|---|---|---|
| `-entry_service` | none | The service the generated workload sends requests to, named as in your traces |
| `-work` | `sleep` | How a service spends the time the model gives it. `sleep` waits. `mmul` keeps a CPU busy |
| `-topo_file` | `topology.json` | The topology to generate from |
| `-model_file` | `causal_info.json` | The model to generate from |

**`-entry_service`**: use the service that receives your system's requests from outside, such as its frontend or gateway. Give its name as it appears in your traces, the service name Jaeger shows for it.

**`-topo_file` and `-model_file`**: change them when you generate from other files, such as the ones an intervention writes.

## Files It Writes

 * The output folder holds everything needed to run the composite: a `docker` folder with one container per service and a `docker-compose.yml`, the `.local.env` file with the services' addresses, and the workload generator in `wlgen`. See [Running a Composite](running.md).
 * The `workflow` and `workloadgen` folders in your wiring module's folder hold the generated code of the services and of the workload generator. `composite` writes them again on every run.

## Following the Quickstart

If you are following the quickstart, these are the steps around this one.

 * Previous step: [Processing Traces](process.md)
 * Next step: [Running a Composite](running.md)

## Further Reading

 * [Live and Static Correction](correction.md) (TODO): how the composite's services keep each request to the model's timing, and when fixed timings work better.
