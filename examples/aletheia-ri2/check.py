"""Generate and test the cart and catalog Blueprint application."""

import argparse
import base64
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import tempfile
from threading import Event, Thread
import time
from urllib.error import HTTPError
from urllib.parse import urlencode, urlsplit
from urllib.request import Request, urlopen


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TIMEOUT = 15
# Palette's generated outcalls use a 64-byte zero-filled workload payload.
PRODUCT = bytes(64)


def run(command, *, cwd, log, env):
    with log.open("wb") as output:
        completed = subprocess.run(command, cwd=cwd, stdout=output, stderr=output, env=env)
    if completed.returncode:
        raise RuntimeError(f"Command failed with status {completed.returncode}. See {log}.")


def prepare_wiring(output):
    # Palette's workflow modules use relative replacements from this layout.
    workdir = output / "examples" / "uber" / "wiring"
    workdir.mkdir(parents=True)
    (output / "plugins").symlink_to(ROOT / "plugins", target_is_directory=True)
    shutil.copytree(ROOT / "runtime", output / "runtime")
    wiring = ROOT / "examples" / "uber" / "wiring"
    for name in ("go.mod", "go.sum", "main.go"):
        shutil.copyfile(wiring / name, workdir / name)
    shutil.copytree(wiring / "specs", workdir / "specs")
    env = dict(os.environ)
    env["GOFLAGS"] = (env.get("GOFLAGS", "") + " -buildvcs=false").strip()
    # The copied wiring module and each generated deployment have their own
    # module or workspace. Let Go discover them from the working directory.
    env.pop("GOWORK", None)
    compiler = output / "wire"
    run(["go", "build", "-mod=mod", "-o", compiler, "."],
        cwd=workdir, log=output / "compiler.log", env=env)
    return compiler, workdir, env


def generate(output, mode, compiler, workdir, env):
    directory = output / mode
    directory.mkdir()
    artifacts = directory / "deployment"
    run([
        compiler, "-w", "default", "-o", artifacts,
        "-topo_file", HERE / "topology.json", "-entry_service", "cart",
        "-storage_choices", HERE / f"{mode}.json",
    ], cwd=workdir, log=directory / "generate.log", env=env)

    workflow = artifacts / "docker" / "cart_ctr" / "cart_proc" / "workflow"

    def adapter(method):
        return next(
            path.stem for path in workflow.glob("palette_datastore_*.go")
            if re.search(rf"\) {method}\(", path.read_text())
        )

    cart_store, catalog_store = adapter("WriteDependent"), adapter("ReadParent")
    for service in ("cart", "catalog", cart_store, catalog_store):
        process = service + "_proc"
        module = artifacts / "docker" / (service + "_ctr") / process
        run(["go", "build", "-o", directory / service, "./" + process],
            cwd=module, log=directory / (service + ".build.log"), env=env)

    return directory, cart_store, catalog_store


def allocate_ports(count):
    with ExitStack() as cleanup:
        sockets = [cleanup.enter_context(socket.socket()) for _ in range(count)]
        for sock in sockets:
            sock.bind(("127.0.0.1", 0))
        return [sock.getsockname()[1] for sock in sockets]


def stop(process):
    if process.poll() is not None:
        return
    process.terminate()
    try:
        process.wait(timeout=5)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()


def start(cleanup, command, port, log):
    with log.open("wb") as output:
        process = subprocess.Popen(command, stdout=output, stderr=output)
    cleanup.callback(stop, process)
    deadline = time.monotonic() + TIMEOUT
    while process.poll() is None and time.monotonic() < deadline:
        try:
            with socket.create_connection(("127.0.0.1", port), timeout=0.2):
                return
        except OSError:
            time.sleep(0.05)
    raise RuntimeError(f"Service did not listen on port {port}. See {log}.")


def address(port):
    return f"127.0.0.1:{port}"


def call(port, method, value=PRODUCT):
    args = json.dumps(base64.b64encode(value).decode())
    request = Request(f"http://{address(port)}/{method}?{urlencode({'args': args})}", method="GET")
    try:
        with urlopen(request, timeout=TIMEOUT + 5) as response:
            result = json.load(response)["Ret0"]
    except HTTPError as error:
        raise RuntimeError(f"{method} failed: {error.read().decode()}") from error
    return None if result is None else base64.b64decode(result)


class ReadGate:
    """Hold a completed ReadParent response while the test deletes its row."""

    def __init__(self, catalog_port):
        self.catalog_port = catalog_port
        self.armed = Event()
        self.read_done = Event()
        self.release = Event()

    def start(self, cleanup):
        gate = self

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                request = f"http://{address(gate.catalog_port)}{self.path}"
                try:
                    with urlopen(request, timeout=TIMEOUT) as response:
                        body = response.read()
                        status = response.status
                except HTTPError as error:
                    body, status = error.read(), error.code
                if gate.armed.is_set() and urlsplit(self.path).path == "/ReadParent" and status == 200:
                    gate.read_done.set()
                    if not gate.release.wait(TIMEOUT):
                        self.send_error(504, "test did not release the completed read")
                        return
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        server = cleanup.enter_context(ThreadingHTTPServer(("127.0.0.1", 0), Handler))
        thread = Thread(target=server.serve_forever, daemon=True)
        thread.start()
        cleanup.callback(thread.join)
        cleanup.callback(server.shutdown)
        cleanup.callback(self.release.set)
        return server.server_port


def expect(actual, expected, description):
    if actual != expected:
        raise AssertionError(f"{description}: expected {expected!r}, got {actual!r}")


def verify(mode, directory, cart_store, catalog_store, mongod):
    cart, catalog, cart_db, catalog_db, cart_api, catalog_api = allocate_ports(6)
    with ExitStack() as cleanup:
        for service, port in (("cart-mongo", cart_db), ("catalog-mongo", catalog_db)):
            data = directory / service
            data.mkdir()
            start(cleanup, [mongod, "--bind_ip", "127.0.0.1", "--port", str(port),
                            "--dbpath", data], port, directory / (service + ".log"))

        start(cleanup, [
            directory / catalog_store,
            f"--{catalog_store}.http.bind_addr={address(catalog_api)}",
            f"--{catalog_store}_backend.dial_addr={address(catalog_db)}",
        ], catalog_api, directory / "catalog-store.log")

        gate = ReadGate(catalog_api) if mode == "ri2" else None
        cart_args = [
            directory / cart_store,
            f"--{cart_store}.http.bind_addr={address(cart_api)}",
            f"--{cart_store}_backend.dial_addr={address(cart_db)}",
        ]
        if gate:
            cart_args.append(f"--{catalog_store}.http.dial_addr={address(gate.start(cleanup))}")
        start(cleanup, cart_args, cart_api, directory / "cart-store.log")

        for service, port, adapter, adapter_port in (
            ("catalog", catalog, catalog_store, catalog_api), ("cart", cart, cart_store, cart_api),
        ):
            start(cleanup, [directory / service, f"--{service}.http.bind_addr={address(port)}",
                            f"--{adapter}.http.dial_addr={address(adapter_port)}"],
                  port, directory / (service + ".log"))

        expect(call(catalog_api, "ReadParent"), None, "parent initially absent")
        call(cart, "AddToCart")
        if gate is None:
            expect(call(cart_api, "ReadDependent"), PRODUCT, "baseline writes without a parent")
            print("Baseline wrote the cart item without reading a parent", flush=True)
            return

        expect(call(cart_api, "ReadDependent"), None, "RI-2 write checks that the parent exists")
        call(catalog_api, "WriteParent")
        expect(call(catalog_api, "ReadParent"), PRODUCT, "seeded product")
        gate.armed.set()
        with ThreadPoolExecutor(max_workers=1) as executor:
            write = executor.submit(call, cart, "AddToCart")
            try:
                if not gate.read_done.wait(TIMEOUT):
                    raise RuntimeError("Cart never completed its peer read")
                call(catalog, "RemoveProduct")
                expect(call(catalog_api, "ReadParent"), None, "parent deleted after the peer read")
                expect(call(cart_api, "ReadDependent"), None, "dependent write still pending")
            finally:
                gate.release.set()
            write.result(timeout=TIMEOUT)
        expect(call(cart_api, "ReadDependent"), PRODUCT, "cart item refers to the deleted product")
        print("RI-2 reproduced: cart item persists after its product is deleted", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mongod", default="mongod", help="path to the MongoDB server executable")
    parser.add_argument("--output", type=Path, help="new directory for the generated deployments and logs")
    args = parser.parse_args()
    mongod = shutil.which(args.mongod)
    if mongod is None:
        parser.error("mongod was not found. Supply its path with --mongod.")
    if args.output is None:
        output = Path(tempfile.mkdtemp(prefix="palette-aletheia-ri2-"))
    else:
        output = args.output.resolve()
        output.mkdir()
    print(f"Generated deployments and logs will be kept in {output}", flush=True)
    compiler, workdir, env = prepare_wiring(output)
    for mode in ("baseline", "ri2"):
        directory, cart_store, catalog_store = generate(output, mode, compiler, workdir, env)
        verify(mode, directory, cart_store, catalog_store, mongod)


if __name__ == "__main__":
    main()
