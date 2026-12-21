<p align="center">
  <img src="docs/assets/palette-logo.png" width=200/>
</p>

# Palette

Palette generates a benchmark system from a microservice system's traces. The generated system, a **composite**, is a set of services that reproduces the observed system's structure, execution patterns and performance. An **intervention** changes the composite to fit your experiment, such as merging it into fewer services or slowing one service down, while keeping the properties you want to preserve.

Using Palette, you can:
 * Learn a model of your system's latency from its Jaeger traces.
 * Generate a composite from that model and run it in Docker, without your system's code, data or dependencies.
 * Shrink a large system into fewer services that still behave like the original end to end.
 * Ask what-if questions, such as how end-to-end latency changes when one service gets slower.

Palette is aimed at **research and experimentation**. It is built on [Blueprint](https://github.com/Blueprint-uServices/blueprint), and the composites it generates are Blueprint applications.

## Status

Palette is a research prototype. Some features may change, and parts of the User Manual may be incomplete.

## Getting Started

See the 📖[Getting Started](docs/manual/gettingstarted.md) page of the User Manual to learn a model from traces and run your first composite.

## Resources

📘[User Manual](docs/manual)

📚[Applications](examples) - the example systems Palette is tested on\
🧰[Interventions Toolbox](docs/manual/toolbox.md) (TODO) - the methods Palette offers for applying interventions to a composite, such as downscaling

## Project

If you plan to use Palette in your research, we recommend reading the paper below, which describes how Palette works and evaluates the composites it generates.

📄[Generating Representative Microservice Benchmarks with Palette](https://arxiv.org/abs/2612.20183)\
&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;Ali Fahad Khan Lodhi, Vaastav Anand, Matheus Stolet, Jonathan Mace, Antoine Kaufmann\
&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;*arXiv:2612.20183, 2026*
