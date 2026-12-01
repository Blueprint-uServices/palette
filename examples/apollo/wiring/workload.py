#!/usr/bin/env python3
"""Runs the build's workload generator ($PALETTE_WLGEN) with the given arguments, here or on --host.

    workload.py [--host H --target-host T] -- <generator arguments>
    recalibrator -workload_cmd 'python ../workload.py [--host H --target-host T] --'

On --host, the load host's /proc/stat cpu line is printed before and after the run.
"""

import argparse
import os
import re
import shlex
import subprocess
import sys


def seconds(duration: str) -> int:
    m = re.fullmatch(r"(\d+)([smh])", duration)
    if not m:
        sys.exit(f"workload.py: cannot read -duration {duration!r}")
    return int(m.group(1)) * {"s": 1, "m": 60, "h": 3600}[m.group(2)]


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--host", help="ssh name of the host to run the generator on")
    p.add_argument("--target-host", help="the name the load host reaches the services by")
    p.add_argument("args", nargs=argparse.REMAINDER, help="-- then the generator's arguments")
    a = p.parse_args()
    args = a.args[1:] if a.args[:1] == ["--"] else a.args
    wlgen = os.environ["PALETTE_WLGEN"]
    if not a.host:
        os.execv(wlgen, [wlgen, *args])

    if not a.target_host:
        sys.exit("workload.py: --host needs --target-host")
    dur = seconds(args[args.index("-duration") + 1]) if "-duration" in args else 120
    dial = {k: v.replace("localhost", a.target_host) for k, v in os.environ.items() if k.endswith("_DIAL_ADDR")}
    ssh = ["ssh", "-o", "BatchMode=yes", a.host]
    rdir = subprocess.run(ssh + ["mktemp -d /tmp/palette_wlgen.XXXXXX"], capture_output=True, text=True,
                          check=True).stdout.strip()
    subprocess.run(["scp", "-q", "-o", "BatchMode=yes", wlgen, f"{a.host}:{rdir}/wlgen_proc"], check=True)
    envs = " ".join(f"{k}={shlex.quote(v)}" for k, v in sorted(dial.items()))
    remote = (f"cd {rdir} && head -1 /proc/stat && ulimit -n \"$(ulimit -Hn)\" && "
              f"timeout {dur + max(120, dur)} env {envs} ./wlgen_proc {' '.join(map(shlex.quote, args))}; "
              f"rc=$?; head -1 /proc/stat; rm -rf {rdir}; exit $rc")
    return subprocess.run(ssh + [remote]).returncode


if __name__ == "__main__":
    sys.exit(main())
