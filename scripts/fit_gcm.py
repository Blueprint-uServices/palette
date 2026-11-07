import argparse
import networkx as nx
import numpy as np
import pandas as pd
import json
import dowhy.gcm as gcm
from dowhy.graph import get_ordered_predecessors
from sklearn.linear_model import LinearRegression
import scipy.stats as stats


def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, help="Path to causal data csv file (API-level fit)")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, help="Where to save the API-level fit")
  parser.add_argument('--state_data', type=str, help="Path to per-state csv file (state-level fit)")
  parser.add_argument('--states_out', type=str, help="Where to save the state-level fit")
  parser.add_argument('--quantile_points', type=int, default=101, help="Number of quantile points (0th through 100th percentile, inclusive) fit per node for empirical noise sampling")

  return parser.parse_args()

def quantiles(values, n=101):
  qs = np.linspace(0, 100, n)
  return [round(float(v), 6) for v in np.percentile(values, qs)]

def clean_data(fname):
  df = pd.read_csv(fname)

  # Drop trace id column
  df = df.drop(["trace_id"], axis=1)

  # Filter out the parent api from the col name
  df.columns = [col.split('-')[0] for col in df.columns]

  overhead_cols = [col for col in df.columns if col.endswith("_overhead")]
  overheads = df[overhead_cols].copy()
  df = df.drop(columns=overhead_cols)

  base_cols = [col for col in df.columns
               if not col.endswith("_call_latency") and not col.endswith("_local_exec")]
  # Add the columns indicating an api was called
  for col in base_cols:
    df[f"{col}_called"] = df[col].notna().astype(int)

  # Rename other columns to latency
  rename_map = {col: f"{col}_latency" for col in base_cols}
  df.rename(columns=rename_map, inplace=True)

  # Set cells with no value to 0 because graphical causal model
  # needs numerical data
  df.fillna(0, inplace=True)

  df.to_csv("output.csv", index=False)
  return df, overheads

def fit_overheads(observations, quantile_points):
  results = []
  for name, values in observations:
    values = np.asarray(values, dtype=float)
    values = values[~np.isnan(values)]
    if len(values) == 0:
      continue
    results.append({
      "name": name,
      "samples": int(len(values)),
      "mean": float(np.mean(values)),
      "stddev": float(np.std(values)),
      "quantiles": quantiles(values, quantile_points),
    })
  return results

def parse_causal_graphs(fname):
  graphs = {}
  concurrent_apis = set()
  with open(fname, 'r') as f:
    data = json.load(f)
    services = data["services"]
    for service in services:
      for api in service["apis"]:
        # Build input for DiGraph
        pairs = []
        for node in api["gcm"]:
          if node["causallinks"] is not None:
            for link in node["causallinks"]:
              link_name = link["link"].split("_a_")
              link_name = link_name[0] if len(link_name) == 1 else link_name[1]
              node_name = node["name"].split("_a_")
              node_name = node_name[0] if len(node_name) == 1 else node_name[1]
              pairs.append((node_name, link_name))

        graphs[api["id"]] = {"graph": pairs, "service": service["name"], "api": api["id"]}

        # Mark this API concurrent if any of its PFA states are concurrent
        for state in api.get("pfa") or []:
          if state.get("isconcurrent"):
            concurrent_apis.add(api["id"])
            break

  return graphs, concurrent_apis

class MaxPredictionModel(gcm.ml.PredictionModel):
  """Structural mechanism for concurrent PFA states: total latency is
  dominated by the slowest child call, not a weighted sum of all children.
  Only maxes over latency columns as the '_called' columns also among the
  parents, carry no information for this computation (the top-level
  API's own '_called' is constant within filtered training data, and
  child '_called' flags are already reflected via the 0 latency sentinel
  for uncalled children).
  """

  def __init__(self, latency_col_idx, exec_col_idx):
    self.latency_col_idx = latency_col_idx
    self.exec_col_idx = exec_col_idx
    self.sklearn_model = LinearRegression()
    self.max_coef_ = 1.0
    self.exec_coef_ = 1.0
    self.intercept_ = 0.0

  def _max_feature(self, X):
    if not self.latency_col_idx:
      return np.zeros((X.shape[0], 0))
    return X[:, self.latency_col_idx].max(axis=1, keepdims=True)

  def fit(self, X, Y):
    y = Y.reshape(-1)
    if self.exec_col_idx:
      # Coefficient pinned at 1: local_exec is the part of the span not covered
      # by a call, so duration = local_exec + coverage by construction. Fitting
      # a slope for it only lets a 0.4% error on a 204ms term buy an 800us
      # intercept, since the intercept sits 204ms outside the data.
      y = y - X[:, self.exec_col_idx].sum(axis=1)
    self.sklearn_model.fit(self._max_feature(X), y)
    if self.latency_col_idx:
      self.max_coef_ = float(self.sklearn_model.coef_[0])
    self.exec_coef_ = 1.0
    self.intercept_ = float(self.sklearn_model.intercept_)

  def predict(self, X):
    pred = self.sklearn_model.predict(self._max_feature(X))
    if self.exec_col_idx:
      pred = pred + X[:, self.exec_col_idx].sum(axis=1)
    return pred.reshape(-1, 1)

  def clone(self):
    return MaxPredictionModel(self.latency_col_idx, self.exec_col_idx)


def fit_model(graph, data, concurrent_apis):
  causal_model = gcm.StructuralCausalModel(nx.DiGraph(graph))
  gcm.auto.assign_causal_mechanisms(causal_model, data)

  for node in causal_model.graph.nodes:
    predecessors = get_ordered_predecessors(causal_model.graph, node)
    if len(predecessors) == 0:
      print("len 0: ", node)
      causal_model.set_causal_mechanism(node, gcm.EmpiricalDistribution())
    elif 'latency' in node:
      is_concurrent_node = any(node == api + "_latency" for api in concurrent_apis)
      if is_concurrent_node:
        latency_col_idx = [i for i, p in enumerate(predecessors) if p.endswith("_call_latency")]
        exec_col_idx = [i for i, p in enumerate(predecessors) if p.endswith("_local_exec")]
        causal_model.set_causal_mechanism(
          node, gcm.AdditiveNoiseModel(MaxPredictionModel(latency_col_idx, exec_col_idx))
        )
      else:
        # Use a linear regressor for other nodes
        causal_model.set_causal_mechanism(node, gcm.AdditiveNoiseModel(gcm.ml.create_linear_regressor()))

  # Fit causal model
  gcm.fit(causal_model, data)
  for node in causal_model.graph.nodes:
    if 'latency' in node:
      parents = get_ordered_predecessors(causal_model.graph, node)
      mechanism = causal_model.causal_mechanism(node)
      coefs = mechanism.prediction_model.sklearn_model.coef_
      for i, parent in enumerate(parents):
        if i < len(coefs):
          print(parent, coefs[i])
  return causal_model

def get_params(api, causal_model, data, is_concurrent, quantile_points):
  params = {"name": api, "predecessors": []}
  target_outcome = api + "_latency"
  target_local_exec = api + "_local_exec"
  mechanism = causal_model.causal_mechanism(target_outcome)
  parents = get_ordered_predecessors(causal_model.graph, target_outcome)
  inputs = data[parents].to_numpy()
  actual = data[target_outcome].to_numpy()
  actual = actual.reshape((actual.shape[0], 1))
  actual_local_exec = data[target_local_exec].to_numpy()
  actual_local_exec = actual_local_exec.reshape(actual_local_exec.shape[0], 1)

  if len(parents) == 2:
    params["model"] = "normal"
    mu_model, sigma_model = stats.norm.fit(actual)
    params["mean"] = mu_model
    params["stderr"] = sigma_model
    params["quantiles"] = quantiles(actual.flatten(), quantile_points)
    return params

  if is_concurrent:
    # Total latency for a concurrent state is dominated by the slowest child
    # call, not a weighted sum. The mechanism (MaxPredictionModel) computes
    # max() over latency parents only; '_called' parents get coeff 0, matching
    # what a linear model learns for a column that carries no information here.
    params["model"] = "concurrent_max"
    for parent in parents:
      if parent.endswith("_call_latency"):
        params["predecessors"].append({"name": parent, "coeff": mechanism.prediction_model.max_coef_})
      elif parent.endswith("_local_exec"):
        params["predecessors"].append({"name": parent, "coeff": mechanism.prediction_model.exec_coef_})
      else:
        params["predecessors"].append({"name": parent, "coeff": 0.0})

    params["intercept"] = mechanism.prediction_model.intercept_

    predicted = mechanism.draw_samples(inputs)
    residuals = actual - predicted
    mu_err, sigma_err = stats.norm.fit(residuals)
    params["err_mean"] = mu_err
    params["err_stddev"] = sigma_err
    params["quantiles"] = quantiles(residuals.flatten(), quantile_points)

    exec = {"model": "normal"}
    mu_model, sigma_model = stats.norm.fit(actual_local_exec)
    exec["mean"] = mu_model
    exec["stderr"] = sigma_model
    exec["quantiles"] = quantiles(actual_local_exec.flatten(), quantile_points)

    params["local_exec"] = exec

    return params

  else:
    # linear_reg branch
    params["model"] = "linear_reg"
    coefs = mechanism.prediction_model.sklearn_model.coef_
    intercept = mechanism.prediction_model.sklearn_model.intercept_
    print(mechanism.prediction_model.sklearn_model.coef_)
    for i, parent in enumerate(parents):
      print(parent, coefs[i])
      params["predecessors"].append({"name": parent, "coeff": coefs[i]})
    params["intercept"] = intercept

    predicted = mechanism.draw_samples(inputs)
    residuals = actual - predicted
    mu_err, sigma_err = stats.norm.fit(residuals)
    params["err_mean"] = mu_err
    params["err_stddev"] = sigma_err
    params["quantiles"] = quantiles(residuals.flatten(), quantile_points)

    exec = {"model": "normal"}
    mu_model, sigma_model = stats.norm.fit(actual_local_exec)
    exec["mean"] = mu_model
    exec["stderr"] = sigma_model
    exec["quantiles"] = quantiles(actual_local_exec.flatten(), quantile_points)

    params["local_exec"] = exec

    return params

def parse_state_graphs(topo_file):
  """Per API: its service, and per pfa state with a gcm: (edges, isconcurrent)."""
  with open(topo_file) as f:
    topo = json.load(f)
  apis = {}
  for service in topo["services"]:
    for api in service["apis"]:
      states = {}
      for state in api.get("pfa") or []:
        if state.get("gcm"):
          edges = [(n["name"], l["link"]) for n in state["gcm"] for l in (n["causallinks"] or [])]
          states[state["id"]] = (edges, state["isconcurrent"])
      apis[api["id"]] = {"service": service["name"], "states": states}
  return apis

def mechanism_params(scm, target, frame, quantile_points):
  model = scm.causal_mechanism(target).prediction_model
  parents = get_ordered_predecessors(scm.graph, target)
  residuals = frame[target].to_numpy() - model.predict(frame[parents].to_numpy()).reshape(-1)
  if isinstance(model, MaxPredictionModel):
    params = {"model": "concurrent_max",
              "predecessors": [{"name": p, "coeff": model.max_coef_} for p in parents],
              "intercept": model.intercept_}
  else:
    coefs = np.ravel(model.sklearn_model.coef_)
    params = {"model": "linear_reg",
              "predecessors": [{"name": p, "coeff": float(c)} for p, c in zip(parents, coefs)],
              "intercept": float(np.ravel(model.sklearn_model.intercept_)[0])}
  params["err_mean"] = float(residuals.mean())
  params["err_stddev"] = float(residuals.std())
  params["quantiles"] = quantiles(residuals, quantile_points)
  return params

def build_scm(edges, target, frame, concurrent):
  graph = nx.DiGraph(edges)
  scm = gcm.StructuralCausalModel(graph)
  parents = get_ordered_predecessors(graph, target)
  for p in parents:
    scm.set_causal_mechanism(p, gcm.EmpiricalDistribution())
  model = (MaxPredictionModel(list(range(len(parents))), []) if concurrent
           else gcm.ml.create_linear_regressor())
  scm.set_causal_mechanism(target, gcm.AdditiveNoiseModel(model))
  # a KeyError here means the graph and the data disagree on a node name
  gcm.fit(scm, frame[list(graph.nodes)])
  return scm

# Visits a concurrent state needs before its max model is fitted rather than
# taken as structural.
MIN_CONCURRENT_FIT = 20

def structural_params(frame, target, parents, concurrent, quantile_points):
  """The model the data defines, with nothing fitted: target = Σ parents, or
  max(parents) for a concurrent state. The noise is whatever that leaves over:
  zero for a start or a single call, the stagger between calls for a
  concurrent state."""
  combined = frame[parents].max(axis=1) if concurrent else frame[parents].sum(axis=1)
  residuals = (frame[target] - combined).to_numpy()
  return {"model": "concurrent_max" if concurrent else "linear_reg",
          "predecessors": [{"name": p, "coeff": 1.0} for p in parents],
          "intercept": 0.0,
          "err_mean": float(residuals.mean()),
          "err_stddev": float(residuals.std()),
          "quantiles": quantiles(residuals, quantile_points)}

def fit_state(rows, edges, concurrent, quantile_points):
  # one row per visit; a state's id fixes its exact set of calls, so no NaNs
  frame = rows.pivot(index=["trace", "span"], columns="column", values="value")
  if concurrent and len(frame) >= MIN_CONCURRENT_FIT:
    scm = build_scm(edges, "__cost", frame, concurrent)
    return mechanism_params(scm, "__cost", frame, quantile_points)
  return structural_params(frame, "__cost", [u for u, _ in edges], concurrent, quantile_points)

def fit_start(rows, api, edges, quantile_points):
  inv = ["trace", "span"]
  local_exec, target = api + "_local_exec", api + "_latency"
  frame = (rows[rows.state == "start"].pivot(index=inv, columns="column", values="value")
           .rename(columns={"__local_exec": local_exec, "__latency": target}))
  costs = rows[(rows.column == "__cost") & (rows.state != "leaf")].pivot(index=inv, columns="state", values="value")
  costs.columns = [s + "__cost" for s in costs.columns]
  frame = frame.join(costs).fillna(0)  # 0 = state not visited in that invocation

  parents = [u for u, _ in edges]
  frame = frame.reindex(columns=parents + [target], fill_value=0)  # a pfa state never visited after pruning
  gap = frame[target] - frame[parents].sum(axis=1)
  print(f"{api}: identity gap mean={gap.mean():.1f} max|gap|={gap.abs().max():.1f}")

  if parents == [local_exec]:
    values = frame[target].to_numpy()
    return {"model": "normal", "mean": float(values.mean()), "stderr": float(values.std()), "quantiles": quantiles(values, quantile_points)}

  # latency = local_exec + Σ cost holds by construction. A regression on it
  # can only recover the 1s and 0s, or, wherever the data breaks the identity,
  # bend the coefficients to explain the break.
  params = structural_params(frame, target, parents, False, quantile_points)
  values = frame[local_exec].to_numpy()
  params["local_exec"] = {"model": "normal", "mean": float(values.mean()), "stderr": float(values.std()), "quantiles": quantiles(values, quantile_points)}
  return params

def main():
  args = parse_args()
  if args.causal_data:
    fit_api_level(args)
  if args.state_data:
    fit_state_level(args)

def fit_state_level(args):
  df = pd.read_csv(args.state_data, dtype={"trace": str, "span": str})
  is_overhead = df.column.str.endswith("_overhead")
  overhead_rows, df = df[is_overhead], df[~is_overhead]
  graphs = parse_state_graphs(args.topology)
  by_service = {}
  for api, rows in df.groupby("api"):
    if api not in graphs:
      print("not in topology, skipped:", api)
      continue
    states = graphs[api]["states"]
    start_edges, _ = states["start"]
    entry = {"name": api, "start": fit_start(rows, api, start_edges, args.quantile_points), "states": []}
    for state, (edges, concurrent) in states.items():
      if state == "start":
        continue
      entry["states"].append({"name": state,
                              **fit_state(rows[rows.state == state], edges, concurrent, args.quantile_points)})
    by_service.setdefault(graphs[api]["service"], []).append(entry)

  observations = ((col[:-len("_overhead")], rows.value.to_numpy()) for col, rows in overhead_rows.groupby("column"))
  out = {"services": [{"name": s, "apis": apis} for s, apis in by_service.items()], "overheads": fit_overheads(observations, args.quantile_points)}
  with open(args.states_out, "w") as f:
    json.dump(out, f, indent=4)


def fit_api_level(args):
  data, overheads = clean_data(args.causal_data)

  services_info = {}
  graphs, concurrent_apis = parse_causal_graphs(args.topology)
  for _, val in graphs.items():
    graph = val["graph"]
    service_name = val["service"]
    api_name = val["api"]
    api_called = api_name + "_called"
    filtered_data = data[data[api_called] != 0]

    # Fit the graphical model to the data
    causal_model = fit_model(graph, filtered_data, concurrent_apis)
    is_concurrent = api_name in concurrent_apis

    # For now just look at noise for latency outcomes
    params = get_params(api_name, causal_model, filtered_data, is_concurrent, args.quantile_points)

    if service_name not in services_info:
      apis = {}
      apis[api_name] = params
      services_info[service_name] = apis
    else:
      services_info[service_name][api_name] = params

  # Parse services info into data format to be consumed by Go
  observations = ((col[:-len("_overhead")], overheads[col].to_numpy()) for col in overheads.columns)
  gcm_params = {"services": [], "overheads": fit_overheads(observations, args.quantile_points)}
  for service_name, apis in services_info.items():
    service = {"name": service_name, "apis": []}
    for api_name, params in apis.items():
      service["apis"].append(params)

    gcm_params["services"].append(service)

  with open(args.out, "w") as f:
    json.dump(gcm_params, f, indent=4)

if __name__ == "__main__":
  main()