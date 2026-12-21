import argparse

import dowhy.gcm as gcm
from gcm_fit.api_level import fit_api_level
from gcm_fit.state_level import fit_state_level

def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, help="Path to causal data csv file (API-level fit)")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, help="Where to save the API-level fit")
  parser.add_argument('--state_data', type=str, help="Path to per-state csv file (state-level fit)")
  parser.add_argument('--states_out', type=str, help="Where to save the state-level fit")
  parser.add_argument('--quantile_points', type=int, default=101, help="Number of quantile points (0th through 100th percentile, inclusive) fit per node for empirical noise sampling")
  parser.add_argument('--chain_transitions', action=argparse.BooleanOptionalAction, default=True, help="Fit transitions conditioned on the call chain")
  parser.add_argument('--chain_execs', action=argparse.BooleanOptionalAction, default=True, help="Fit local execs conditioned on the caller and grandparent")
  parser.add_argument('--latent_class', action=argparse.BooleanOptionalAction, default=True, help="Fit the latent class (needs --chain_execs: its terms are chain exec terms)")
  parser.add_argument('--latent_class_hops', action=argparse.BooleanOptionalAction, default=False, help="Also look for the slow class in the network waits (*_overhead), and fit separate network overheads for slow and fast requests")

  return parser.parse_args()

def main():
  args = parse_args()
  gcm.config.disable_progress_bars()
  if args.causal_data:
    fit_api_level(args)
  if args.state_data:
    fit_state_level(args)

if __name__ == "__main__":
  main()
