"""
kstest.py - Kolmogorov-Smirnov Statistical Test

This script performs Kolmogorov-Smirnov (KS) tests on latency distributions
extracted from distributed traces. The KS test is a non-parametric statistical
test that compares two distributions to assess differences.

It processes OpenTelemetry traces to extract service API latencies and performs
statistical testing between original and regenerated traces. The KS statistic
indicates how different the distributions are (lower values = more similar).

Dependencies:
  - numpy: Numerical array operations
  - scipy: Statistical functions

Usage:
  python kstest.py <original_traces.json> <regenerated_traces.json>

Output:
  - Prints KS statistic for each service-API combination
  - KS statistic range: [0, 1] where 0 means identical distributions

The Kolmogorov-Smirnov test helps validate that generated code produces
statistically similar latency distributions to the original system.
"""

import json
import sys
import numpy as np
import scipy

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

def ks_test(stats_original, stats_compare):
    """Perform Kolmogorov-Smirnov tests on latency distributions.

    For each service-API combination, compares the latency distribution
    from original traces with that from regenerated traces using the
    Kolmogorov-Smirnov test.

    The KS statistic measures the maximum vertical distance between
    the two empirical CDFs (0 = identical, 1 = completely different).

    Args:
        stats_original: ServiceStats from original traces
        stats_compare: ServiceStats from regenerated/simulated traces
    """
    latencies_orig = stats_original.latencies
    latencies_compare = stats_compare.latencies

    for api in latencies_orig:
        # Perform two-sample KS test
        statistic, p_value = scipy.stats.ks_2samp(latencies_orig[api], latencies_compare[api])
        print("API: " + api)
        print("KS Statistic: " + str(statistic))
        print("P-value: " + str(p_value))
        print("---")

def main():
    """Main entry point for KS statistical testing."""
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

          ks_test(stats_original, stats_compare)


if __name__ == '__main__':
    main()