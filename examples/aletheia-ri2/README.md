# Generate and analyze a cart integrity violation

This Palette example generates a Blueprint cart service and catalog service, backed by two MongoDB instances. Both builds use [the same topology](topology.json). The [baseline](baseline.json) uses native MongoDB realizations. The [RI-2 build](ri2.json) overrides only `WriteDependent`, which reads the product from the catalog before writing its reference to the cart.

## Generate and run both applications

Install Git, Go 1.26 or newer, and Python 3.9 or newer. Put the `mongod` executable on your path or pass its location with `--mongod`. The local check starts both databases and the generated Go processes on loopback. The Aletheia steps also require Make. [MongoDB Community Server](https://www.mongodb.com/try/download/community)

From the Palette checkout root, run the following in Bash.

```bash
palette_root="$PWD"
demo_dir="$(mktemp -d)"
python3 examples/aletheia-ri2/check.py --output "$demo_dir/generated"
```

The script builds the Palette wiring compiler and uses its `default` wiring spec with `-topo_file`, `-entry_service cart`, and `-storage_choices` for each configuration. It builds and runs the resulting Blueprint HTTP services. The two deployments and their process logs stay under `$demo_dir/generated/{baseline,ri2}`. The generated Go sources for the RI-2 build are in `$demo_dir/generated/ri2/deployment/docker/cart_ctr/cart_proc/workflow/`.

The baseline writes a cart item while its product is absent. The RI-2 build skips the write when the product is already absent. The test then seeds a product and calls `AddToCart` while a test proxy holds the completed catalog read response. A separate `RemoveProduct` request deletes the product. The proxy releases the read, and the test checks that the generated cart service commits a reference to the deleted product. This schedules the race deterministically through the generated HTTP endpoints and verifies the stored records.

## Analyze the generated Go code with Aletheia

Use the same Bash shell. These commands register the exact generated Go files that implement the cart write and the catalog read and delete. The [Blueprint wiring spec](analysis/spec.go.txt) exposes both storage adapters as analysis entry points using the same MongoDB names as the deployment. This Aletheia revision rejects Go channel sends in Palette's generated HTTP-facing workflow methods, so the registration starts at their storage adapters. Those adapters implement the cross-service call and both sides of the race. [Aletheia Blueprint registration guide](https://github.com/aletheia-microservices/aletheia/blob/52ee761e1015eae4bf9507953490b1222ec1c2f4/docs/pages/app-registry/blueprint-application.md)

```bash
git clone https://github.com/aletheia-microservices/aletheia.git "$demo_dir/aletheia"
cd "$demo_dir/aletheia"
git checkout --detach 52ee761e1015eae4bf9507953490b1222ec1c2f4
git submodule update --init --recursive

app="blueprint/examples/palette_ri2"
generated="$demo_dir/generated/ri2/deployment/docker/cart_ctr/cart_proc/workflow"
mkdir -p "$app/workflow/workflow" "$app/wiring/specs"
cp "$generated"/palette_datastore_*.go "$app/workflow/workflow/"
cp "$palette_root/examples/aletheia-ri2/analysis/spec.go.txt" "$app/wiring/specs/default.go"

for module in workflow wiring; do
    printf 'module github.com/blueprint-uservices/blueprint/examples/palette_ri2/%s\n\ngo 1.26.0\n' \
        "$module" > "$app/$module/go.mod"
done

cat >> registry/apps.yaml <<'YAML'

  - name: palette_ri2
    app_root: github.com/blueprint-uservices/blueprint/examples/palette_ri2
    package_path: palette_ri2/workflow/workflow
    spec_name: palette_ri2_default
    spec_path: github.com/blueprint-uservices/blueprint/examples/palette_ri2/wiring/specs
YAML

make registry
./bin/aletheia --init palette_ri2
./bin/aletheia --debug palette_ri2
cat output/palette_ri2/analysis/foreign-key-concurrency.txt
```

The registry entry selects the Go package and wiring spec. Aletheia builds SSA from the generated source and saves it in `output/palette_ri2/ssa/workflow.ssa`. The foreign-key concurrency report contains one warning pairing `DeleteParent` on `products` with `WriteDependent` on `items`, with `ProductRef` as the written field.
