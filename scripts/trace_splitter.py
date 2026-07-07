"""
trace_splitter.py - Trace File Splitting Utility

This script splits a single OpenTelemetry trace file containing multiple traces
into individual trace files, one per file.

Input: A JSON file containing an array of traces
Output: Individual JSON files, one per trace (named by trace ID)

This is useful for:
  - Splitting large multi-trace files for individual analysis
  - Preparing traces for distributed processing
  - Organizing trace data by trace ID

Dependencies:
  - json: JSON file handling
  - os: File system operations

Usage:
  python trace_splitter.py <input_traces.json> <output_directory>

Example:
  python trace_splitter.py all_traces.json ./traces_split/

This creates files like:
  - ./traces_split/trace_id_1.json
  - ./traces_split/trace_id_2.json
  - etc.
"""

import json
import sys
import os

def main():
    """Split a multi-trace JSON file into individual trace files.

    Reads a JSON file containing an array of traces and writes each trace
    to a separate JSON file named by its trace ID.

    Usage: python trace_splitter.py <input_file> <output_directory>
    """
    if len(sys.argv) != 3:
        print("Usage: python trace_splitter.py <input_filename> <outdir>")
        sys.exit(1)

    in_filename = sys.argv[1]
    outdir = sys.argv[2]

    # Read the input file containing multiple traces
    with open(in_filename, 'r') as inf:
        raw_data = inf.read()
        trace_data = json.loads(raw_data)

        # Process each trace
        for d in trace_data["data"]:
            # Extract trace ID for filename
            tid = d["traceID"]
            fname = os.path.join(outdir, tid + ".json")

            # Write individual trace to file
            with open(fname, 'w+') as outf:
                obj = {}
                obj['data'] = [d]
                outf.write(json.dumps(obj))

        print(f"Split {len(trace_data['data'])} traces into {outdir}")

if __name__ == '__main__':
    main()
