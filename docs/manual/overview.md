# Palette Overview

Palette turns traces of a microservice system into a composite of that system. We recommend reading the [paper](https://arxiv.org/abs/2612.20183) for Palette's goals and how well its composites match the systems they model.

## From Traces to a Running Composite

 1. **Collect traces.** Run your system under load with Jaeger tracing, and export the traces as JSON. See [Traces](traces.md).
 1. **Process the traces.** The `process` spec reads the traces, works out which services and APIs exist and how they call each other, and learns how long each part takes. It writes the **topology**, the services and their calls, and the **model**, their timings. See [Processing Traces](process.md).
 1. **Apply interventions, if you need them.** For example, `downscale` merges the topology into fewer services. See [Interventions Toolbox](toolbox.md) (TODO).
 1. **Generate the composite.** The `composite` spec generates a service for each service in the topology, each one timed by the model. See [Generating a Composite](composite.md).
 1. **Run the composite.** You build and start it with Docker Compose, and drive it with the generated workload generator. See [Running a Composite](running.md).

Processing, interventions and generating the composite are each a **spec** you run from your system's wiring module, and each writes files that the next one reads.

## Anatomy of an Example

Each example in [examples](../../examples) has a `wiring` module, and some also have the system's own code.

 * `wiring` is a Go module whose `main.go` runs one spec per call, chosen with `-w`. Its `specs` folder holds the specs, such as `process`, `composite` and `downscale`. This is the module you create for your own system.
 * `workflow` and `workloadgen` hold a system's real services and its workload generator. Only examples you can run for real have them, such as [Apollo](../../examples/apollo). The [template](../../examples/template) has neither, because Palette needs only your system's traces.

## Anatomy of the Repository

 * [examples](../../examples) holds the example systems.
 * [plugins/palette](../../plugins/palette) holds what the specs call: trace processing, the toolbox and code generation.
