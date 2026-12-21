# Creating a Wiring Module

A **wiring module** is the Go module you run Palette's steps from. Each step is a spec, and the module's `main.go` runs the spec you choose with `-w`. You create one wiring module per system you model.

## Copy the Template

The [template](../../examples/template/wiring) holds a wiring module with the two specs every system needs: `process` and `composite`.

Your wiring module must live in the Palette repository at `examples/<system>/wiring`, because the specs find Palette's scripts from there. From the root of the repository, copy the template:

```bash
cp -r examples/template examples/<system>
```

Then give the module your system's name. In `examples/<system>/wiring/go.mod`, change the module line to:

```
module github.com/blueprint-uservices/palette/examples/<system>/wiring
```

In `examples/<system>/wiring/main.go`, change the import of `specs` to match, and set `name` to your system's name.

Finally, add the module to the Go workspace:

```bash
go work use ./examples/<system>/wiring
```

## Run a Spec

Run every spec from your wiring module's folder:

```bash
cd examples/<system>/wiring
```

To list the specs and their flags:

```bash
go run . -h
```

To run a spec, name it with `-w` and give an output folder with `-o`:

```bash
go run . -w <spec> -o <output folder> <flags>
```

The specs write their files into this folder, and the next spec reads them from here.

## Add More Specs

The template has only `process` and `composite`. Interventions, such as downscaling, come with their own specs. To use one, copy its spec file from an example into your `specs` folder and add it to the list in `main.go`. Each intervention's page names the file to copy.

## Following the Quickstart

If you are following the quickstart, these are the steps around this one.

 * Previous step: [Getting Started](gettingstarted.md)
 * Next step: [Traces](traces.md)
