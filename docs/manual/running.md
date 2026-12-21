# Running a Composite

The composite runs as Docker containers, one per service, with Jaeger collecting its traces. A generated workload generator sends it requests. This page starts the composite, drives it, and collects its traces so you can compare them with your system's.

## Start the Composite

From the output folder you gave `composite`, copy the services' addresses to where Docker Compose reads them:

```bash
cp .local.env docker/.env
```

Then build and start the containers:

```bash
cd docker
```

```bash
docker compose build
```

```bash
docker compose up -d
```

## Send Requests

The workload generator reads the services' addresses from `.local.env`. From the output folder, load them:

```bash
set -a; . ./.local.env; set +a
```

Then send requests to the entry service's APIs:

```bash
./wlgen/wlgen_proc/wlgen_proc/wlgen_proc -tput <requests per second> -duration <duration> -<API> <share>
```

It writes the start, duration and error status of each request to `stats.csv` in the output folder.

## Knobs

| Flag | Default | What it decides |
|---|---|---|
| `-tput` | `1000` | Requests per second |
| `-duration` | `1m` | How long to send requests, such as `5m` |
| `-<API>` | `0` | The percentage of requests that go to each API of the entry service. Give one flag per API you want to call, adding up to 100 |

**`-tput`**: use the request rate your traces were collected at, so the composite runs under the same load as your system did.

**`-<API>`**: the flags are named after the entry service's APIs. List them with `-h`. To mirror your system, give each API the percentage of requests it had in your traces. The workload generator does not start unless the percentages add up to exactly 100.

## Collect the Composite's Traces

The composite's Jaeger serves its query API on the port in `JAEGER_UI_BIND_ADDR` in `.local.env`. Fetch the traces the same way as from your system (see [Traces](traces.md)), with the entry service named as in your traces:

```bash
curl -s "http://localhost:<port>/api/traces?service=<entry service>&limit=<number of traces>" -o <composite trace folder>/traces.json
```

## Stop the Composite

From the `docker` folder:

```bash
docker compose down
```

## Following the Quickstart

If you are following the quickstart, this is its last step.

 * Previous step: [Generating a Composite](composite.md)

## Further Reading

 * [Interventions Toolbox](toolbox.md) (TODO): change the composite to fit your experiment, such as merging it into fewer services or slowing one service down.
