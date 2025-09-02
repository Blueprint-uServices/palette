import json
import sys
import numpy as np
import scipy
import matplotlib.pyplot as plt

import matplotlib
matplotlib.rcParams['pdf.fonttype'] = 42
matplotlib.rcParams['ps.fonttype'] = 42

LEGEND_SIZE=15
LABEL_SIZE=18
TICK_SIZE=15
FIG_W_SIZE=6
FIG_H_SIZE=3
META_WIDTH = 5

def get_op_name(name):
    return name.split('_')[-1]

class ServiceStats:

    def __init__(self):
        self.num_traces = 0
        # TODO: Add other fields for tracking stats for different services
        # Key is the serviceName_apiName, Value is an array of latencies!
        self.latencies = {}

    def process_trace(self, trace):
        # Increment the processed traces counter

        self.num_traces += 1

        # TODO: Create a mapping between the service_name and process_id
        # Hint: Use the trace['processes'] field to get all process-service mappings
        mapping = {}
        for k, v in trace["processes"].items():
            pid = k
            service_name = v["serviceName"]
            mapping[pid] = service_name

        # TODO: Process each span for the trace
        # Hint: Use the trace['spans'] field to get all spans
        # The relevant fields for the span json object are as follows:
        #    operationName: Name of the operation; For your stats analysis only focus on the spans that look like [service_name]Server_[api_name]
        #    duration: duration of the operation in microseconds
        #    processID: process_id which should be used as a key in the process-service mapping to get the service name
        for s in trace['spans']:
            if "Server" not in s['operationName']:
                continue
            op_name = get_op_name(s['operationName'])
            service_name = mapping[s['processID']]
            key = service_name + "," + op_name
            if key not in self.latencies:
                self.latencies[key] = []
            self.latencies[key] += [s['duration']]

        return

def plot_cdf(stats_original, stats_compare):
    latencies_orig = stats_original.latencies
    latencies_compare = stats_compare.latencies

    for api in latencies_orig:
        save_path = f"{api}.pdf"
        fig = plt.figure(figsize=(6,3))
        n1 = len(latencies_orig[api])
        durs1 = np.sort(latencies_orig[api]) / 1e3
        y1 = np.arange(n1) / float(n1)
        plt.plot(durs1, y1, label="Original", linestyle='-', color='black')
        n2 = len(latencies_compare[api])
        durs2 = np.sort(latencies_compare[api]) / 1e3
        y2 = np.arange(n2) / float(n2)
        plt.plot(durs2, y2, label="Regenerated", linestyle='--', color='red')
        plt.xlabel('Latency (ms)', fontsize=LABEL_SIZE)
        plt.ylabel('CDF', fontsize=LABEL_SIZE)
        plt.xticks(fontsize=TICK_SIZE)
        plt.yticks(fontsize=TICK_SIZE)
        plt.legend(fontsize=LEGEND_SIZE)
        plt.grid(True)
        plt.tight_layout()
        plt.savefig(save_path, bbox_inches='tight')
        print(f"Saved CDF plot to: {save_path}")

def main():
    if len(sys.argv) != 3:
        print("Usage: python kstest.py <path/to/original_traces.json> <path/to/compare_traces.json>")
        sys.exit(1)

    original_traces_file = sys.argv[1]
    compare_traces_file = sys.argv[2]
    with open(original_traces_file, 'r') as inf_original:
        with open(compare_traces_file, 'r') as inf_compare:
          data_original = inf_original.read()
          data_compare = inf_compare.read()
          all_traces_original = json.loads(data_original)
          all_traces_compare = json.loads(data_compare)
          stats_original = ServiceStats()
          stats_compare = ServiceStats()
          for t in all_traces_original['data']:
              stats_original.process_trace(t)

          for t in all_traces_compare['data']:
              stats_compare.process_trace(t)

          plot_cdf(stats_original, stats_compare)
          

if __name__ == '__main__':
    main()