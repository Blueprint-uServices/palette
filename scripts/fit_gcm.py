import argparse
import json

import networkx as nx
import numpy as np
import pandas as pd
import dowhy.gcm as gcm
import scipy.stats as stats

try:
  from dowhy.graph import get_ordered_predecessors as _dowhy_order
except ImportError:
  try:
    from dowhy.gcm.graph import get_ordered_predecessors as _dowhy_order
  except ImportError:
    _dowhy_order = None


def ordered_predecessors(graph, node):
  return _dowhy_order(graph, node) if _dowhy_order else sorted(graph.predecessors(node))


def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, required=True, help="Path to causal data csv file")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, required=True, help="Path and name of where to save the output")
  parser.add_argument('--quantile_points', type=int, default=101, help="Number of quantile points (0th through 100th percentile, inclusive) fit per node for empirical noise sampling")

  return parser.parse_args()

def quantiles(values, n=101):
  qs = np.linspace(0, 100, n)
  return [round(float(v), 6) for v in np.percentile(values, qs)]

STATE_KEY_SEP = "::"
STATE_COST_COLUMN = "__cost"
OVERHEAD_STATE_KEY = "__overheads"
START_STATE = "start"
# Below this many visits a regression describes the sample rather than the state,
# so its own durations are used directly instead.
MIN_ROWS_FOR_REGRESSION = 20


def load_visits(fname):
  """Read the long causal data into one frame per PFA state.

  The file holds one (state, visit, column, value) row per value observed.

  A callee absent from a visit stays absent. Not called and returned instantly
  are different facts, and a state's model is fitted on the visits where its
  callees were actually reached.
  """
  df = pd.read_csv(fname)

  overhead_rows = df[df["state"] == OVERHEAD_STATE_KEY]
  overheads = pd.DataFrame()
  if not overhead_rows.empty:
    overheads = overhead_rows.pivot(index="visit", columns="column", values="value")

  states = {}
  for key, rows in df[df["state"] != OVERHEAD_STATE_KEY].groupby("state"):
    states[key] = rows.pivot(index="visit", columns="column", values="value")
  return states, overheads


def fit_overheads(overheads, quantile_points):
  results = []
  for col in overheads.columns:
    values = overheads[col].dropna().to_numpy()
    if len(values) == 0:
      continue
    results.append({
      "name": col[:-len("_overhead")],
      "samples": int(len(values)),
      "mean": float(np.mean(values)),
      "stddev": float(np.std(values)),
      "quantiles": quantiles(values, quantile_points),
    })
  return results

def state_models(fname):
  out = []
  with open(fname, "r") as f:
    data = json.load(f)
    for service in data["services"]:
      for api in service["apis"]:
        for state in api.get("pfa") or []:
          if state["id"] == START_STATE:
            continue
          members = [oc["name"] + "_call_latency" for oc in (state.get("outcalls") or [])]
          out.append({
            "service": service["name"],
            "api": api["id"],
            "state": state["id"],
            "key": api["id"] + STATE_KEY_SEP + state["id"],
            "concurrent": bool(state.get("isconcurrent")),
            "members": members,
          })
  return out


class MaxPredictionModel(gcm.ml.PredictionModel):
  """Structural mechanism for concurrent PFA states: total latency is
  dominated by the slowest child call, not a weighted sum of all children.
  Only maxes over latency columns as the '_called' columns also among the
  parents, carry no information for this computation (the top-level
  API's own '_called' is constant within filtered training data, and
  child '_called' flags are already reflected via the 0 latency sentinel
  for uncalled children).
  """

  def __init__(self, latency_col_idx):
    self.latency_col_idx = latency_col_idx
    self.intercept_ = 0.0  # learned during fit()

  def fit(self, X, Y):
    row_max = X[:, self.latency_col_idx].max(axis=1, keepdims=True)
    Y = Y.reshape(row_max.shape)
    self.intercept_ = float(np.mean(Y - row_max))

  def predict(self, X):
    row_max = X[:, self.latency_col_idx].max(axis=1, keepdims=True)
    return row_max + self.intercept_

  def clone(self):
    return MaxPredictionModel(self.latency_col_idx)


class SumPredictionModel(gcm.ml.PredictionModel):
  """Structural mechanism for sequential PFA states.

  A state's cost is measured from the end of the previous state to the end of
  this one, so it is the parent's own work plus the wall-clock its calls
  covered. A microsecond more waiting on a callee is a microsecond more cost:
  the coefficient is fixed at 1 by that definition, not an empirical quantity.

  Estimating it instead let it float, because the fitted slope is
  r * sd(cost)/sd(latency) and a callee whose latency barely varies gives it no
  leverage. On the Uber dump that reached 4506 for a correlation of 0.116 - a
  95% interval of [-25, 1478] around a true value of 1, reported as its
  midpoint. Harmless in-sample, where latency spans 52us, and a 20 second sleep
  once the generated callee returns something outside that range.

  Only the offset - the parent's own work - is learned. Latency columns are
  summed; the '_called' columns also among the parents carry no information
  here, as an uncalled child already reads 0.
  """

  def __init__(self, latency_col_idx):
    self.latency_col_idx = latency_col_idx
    self.intercept_ = 0.0  # learned during fit()

  def fit(self, X, Y):
    row_sum = X[:, self.latency_col_idx].sum(axis=1, keepdims=True)
    Y = Y.reshape(row_sum.shape)
    self.intercept_ = float(np.mean(Y - row_sum))

  def predict(self, X):
    row_sum = X[:, self.latency_col_idx].sum(axis=1, keepdims=True)
    return row_sum + self.intercept_

  def clone(self):
    return SumPredictionModel(self.latency_col_idx)


def state_graph(members):
  edges = []
  for m in members:
    edges.append((m.replace("_call_latency", "_called"), m))
    edges.append((m, STATE_COST_COLUMN))
  return edges


def prepare_frame(frame, members):
  data = frame[[STATE_COST_COLUMN] + members].copy()
  for m in members:
    data[m.replace("_call_latency", "_called")] = data[m].notna().astype(int)
  return data.fillna(0)


def fit_state(model, frame, quantile_points):
  params = {"name": model["key"], "predecessors": []}
  if frame is None or STATE_COST_COLUMN not in frame:
    params["model"] = "normal"
    params["mean"] = 0.0
    params["stderr"] = 0.0
    params["quantiles"] = [0.0] * quantile_points
    return params

  actual = frame[STATE_COST_COLUMN].to_numpy(dtype=float).reshape(-1, 1)
  members = [m for m in model["members"] if m in frame.columns]

  # Nothing to regress on: the state is its own work, or was seen too few times
  # for a regression to describe anything but the sample.
  if not members or len(actual) < MIN_ROWS_FOR_REGRESSION:
    params["model"] = "normal"
    mu, sigma = stats.norm.fit(actual)
    params["mean"] = mu
    params["stderr"] = sigma
    params["quantiles"] = quantiles(actual.flatten(), quantile_points)
    return params

  data = prepare_frame(frame, members)
  causal_model = gcm.StructuralCausalModel(nx.DiGraph(state_graph(members)))
  gcm.auto.assign_causal_mechanisms(causal_model, data)

  for node in causal_model.graph.nodes:
    predecessors = ordered_predecessors(causal_model.graph, node)
    if len(predecessors) == 0:
      causal_model.set_causal_mechanism(node, gcm.EmpiricalDistribution())
    elif node == STATE_COST_COLUMN and model["concurrent"]:
      latency_col_idx = [i for i, p in enumerate(predecessors) if p.endswith("_call_latency")]
      causal_model.set_causal_mechanism(
        node, gcm.AdditiveNoiseModel(MaxPredictionModel(latency_col_idx)))
    elif node == STATE_COST_COLUMN:
      latency_col_idx = [i for i, p in enumerate(predecessors) if p.endswith("_call_latency")]
      causal_model.set_causal_mechanism(
        node, gcm.AdditiveNoiseModel(SumPredictionModel(latency_col_idx)))
    else:
      causal_model.set_causal_mechanism(
        node, gcm.AdditiveNoiseModel(gcm.ml.create_linear_regressor()))

  gcm.fit(causal_model, data)

  mechanism = causal_model.causal_mechanism(STATE_COST_COLUMN)
  parents = ordered_predecessors(causal_model.graph, STATE_COST_COLUMN)
  inputs = data[parents].to_numpy()

  if model["concurrent"]:
    params["model"] = "concurrent_max"
    for parent in parents:
      params["predecessors"].append(
        {"name": parent, "coeff": 1.0 if parent.endswith("_call_latency") else 0.0})
    params["intercept"] = mechanism.prediction_model.intercept_
  else:
    params["model"] = "linear_reg"
    for parent in parents:
      params["predecessors"].append(
        {"name": parent, "coeff": 1.0 if parent.endswith("_call_latency") else 0.0})
    params["intercept"] = mechanism.prediction_model.intercept_

  # draw_samples returns the prediction plus a freshly drawn noise sample, so
  # subtracting it gives the difference of two independent residuals - symmetric
  # about zero whatever the real shape, and sqrt(2) too wide. The residual is the
  # prediction error alone.
  residuals = actual - mechanism.prediction_model.predict(inputs)
  mu_err, sigma_err = stats.norm.fit(residuals)
  params["err_mean"] = mu_err
  params["err_stddev"] = sigma_err
  params["quantiles"] = quantiles(residuals.flatten(), quantile_points)
  return params


def main():
  args = parse_args()

  states, overheads = load_visits(args.causal_data)

  services_info = {}
  fitted = 0
  no_data = 0
  for model in state_models(args.topology):
    frame = states.get(model["key"])
    if frame is None:
      no_data += 1
    else:
      fitted += 1
    params = fit_state(model, frame, args.quantile_points)
    # Carried so generated code can attach the sampler to the right state.
    params["api"] = model["api"]
    params["state"] = model["state"]

    service = services_info.setdefault(model["service"], {})
    service.setdefault(model["api"], []).append(params)

  print(f"fitted {fitted} states, {no_data} with no observations")

  gcm_params = {"services": [], "overheads": fit_overheads(overheads, args.quantile_points)}
  for service_name, apis in services_info.items():
    service = {"name": service_name, "apis": []}
    for api_name, state_params in apis.items():
      service["apis"].append({"name": api_name, "states": state_params})
    gcm_params["services"].append(service)

  with open(args.out, "w") as f:
    json.dump(gcm_params, f, indent=4)

if __name__ == "__main__":
  main()
