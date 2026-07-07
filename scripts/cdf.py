"""
cdf.py - Latency CDF Extraction and Comparison

This script extracts Cumulative Distribution Function (CDF) data from distributed traces
and generates comparison plots between original and regenerated/simulated traces.

It processes OpenTelemetry traces to extract service API latencies and creates PDF plots
showing the latency distributions, enabling visual validation of trace quality and fidelity.

Dependencies:
  - numpy: Numerical array operations
  - scipy: Scientific computing functions
  - matplotlib: Plotting library

Usage:
  python cdf.py <original_traces.json> <regenerated_traces.json>

Output:
  - PDF files for each service-API combination with CDF plots
  - File naming: {service_name},{api_name}.pdf

The plots compare original traced latencies with regenerated latencies to assess
how well the generated code reproduces the original system behavior.
"""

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
    """Extract the API name from an operation name.

    Operation names in traces follow format: ServerServiceName_APIName
    This function extracts just the APIName part.
    """
    return name.split('_')[-1]

class ServiceStats:
    """Collects and organizes latency statistics from OpenTelemetry traces.

    Processes OpenTelemetry JSON traces to extract per-API latency observations,
    organized by service name and API name.
    """

    def __init__(self):
        """Initialize statistics collector."""
        self.num_traces = 0
        # Key is the serviceName,apiName, Value is an array of latencies in microseconds
        self.latencies = {}

    def process_trace(self, trace):
        """Process a single trace to extract latencies.

        For each trace:
        1. Maps process IDs to service names
        2. Extracts server-side spans (API method invocations)
        3. Records latency for each service-API combination

        Args:
            trace: A single OpenTelemetry trace object containing:
              - processes: Mapping of process ID to service name
              - spans: Array of spans with timing information
        """
        # Increment the processed traces counter
        self.num_traces += 1

        # Create a mapping between process_id and service_name
        mapping = {}
        for k, v in trace["processes"].items():
            pid = k
            service_name = v["serviceName"]
            mapping[pid] = service_name

        # Process each span in the trace
        # Focus on server-side spans (those containing "Server" in operation name)
        # Format: ServerServiceName_APIName
        for s in trace['spans']:
            if "Server" not in s['operationName']:
                continue
            op_name = get_op_name(s['operationName'])
            service_name = mapping[s['processID']]
            key = service_name + "," + op_name
            if key not in self.latencies:
                self.latencies[key] = []
            # Duration is in microseconds from the trace
            self.latencies[key] += [s['duration']]

        return

def plot_cdf(stats_original, stats_compare):
    """Generate CDF comparison plots for each service-API combination.

    Creates PDF plots comparing latency distributions between original and
    regenerated traces for each service-API pair. Helps validate that the
    generated code faithfully reproduces the original execution patterns.

    Args:
        stats_original: ServiceStats from original traces
        stats_compare: ServiceStats from regenerated/simulated traces
    """
    latencies_orig = stats_original.latencies
    latencies_compare = stats_compare.latencies

    for api in latencies_orig:
        save_path = f"{api}.pdf"
        fig = plt.figure(figsize=(6,3))
        # Plot original trace CDF
        n1 = len(latencies_orig[api])
        durs1 = np.sort(latencies_orig[api]) / 1e3  # Convert microseconds to milliseconds
        y1 = np.arange(n1) / float(n1)
        plt.plot(durs1, y1, label="Original", linestyle='-', color='black')
        # Plot regenerated trace CDF
        n2 = len(latencies_compare[api])
        durs2 = np.sort(latencies_compare[api]) / 1e3  # Convert microseconds to milliseconds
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
    """Main entry point for CDF extraction and plotting."""
    if len(sys.argv) != 3:
        print("Usage: python cdf.py <path/to/original_traces.json> <path/to/compare_traces.json>")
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