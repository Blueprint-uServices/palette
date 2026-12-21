# Requirements

To generate and run a benchmark with Palette, the machine you work on needs the tools listed here.

## Go

Palette requires Go 1.25 or higher.

## Python

Palette fits its models with a Python script, so it needs Python 3.12 or higher with `dowhy` installed. Installing `dowhy` also installs the other packages the script uses.

Palette runs the script as `python`, so make sure `python` on your `PATH` is the one with `dowhy`. A virtual environment works well for this:

```bash
python3 -m venv .venv
```

```bash
.venv/bin/pip install dowhy
```

```bash
source .venv/bin/activate
```

## Docker

Palette runs your system's composite in Docker containers, so you need Docker with Docker Compose.

## Blueprint Prerequisites

Composites are Blueprint applications. If your system's services talk over gRPC, you also need the gRPC prerequisites from Blueprint's [gRPC plugin](https://github.com/Blueprint-uServices/blueprint/tree/main/plugins/grpc).
