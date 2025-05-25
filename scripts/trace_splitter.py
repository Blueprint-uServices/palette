import json
import sys
import os

def main():
    if len(sys.argv) != 3:
        print("Usage: python trace_splitter.py <input_filename> <outdir>")
        sys.exit(1)
    in_filename = sys.argv[1]
    outdir = sys.argv[2]
    with open(in_filename, 'r') as inf:
        raw_data = inf.read()
        trace_data = json.loads(raw_data)
        for d in trace_data["data"]:
            tid = d["traceID"]
            fname = os.path.join(outdir, tid + ".json")
            with open(fname, 'w+') as outf:
                obj = {}
                obj['data'] = [d]
                outf.write(json.dumps(obj))

if __name__ == '__main__':
    main()
