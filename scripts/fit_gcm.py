import argparse
import networkx as nx
import numpy as np
import pandas as pd
import json
import dowhy.gcm as gcm
import scipy.stats as stats

def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, required=True, help="Path to causal data csv file")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, required=True, help="Path and name of where to save the output")
  parser.add_argument('--quantile_points', type=int, default=101, help="Number of quantile points (0th through 100th percentile, inclusive) fit per node for empirical noise sampling")
  parser.add_argument('--min_samples', type=int, default=5, help="Rows an API needs before a causal model is fitted for it. Below this, or with more parents than rows, it falls back to its own observed latency distribution. Five is DoWhy's floor: it selects a mechanism by five-fold cross-validation")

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

  base_cols = [col for col in df.columns if not col.endswith("_call_latency")]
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

def fit_model(graph, data, concurrent_apis):
  causal_model = gcm.StructuralCausalModel(nx.DiGraph(graph))
  gcm.auto.assign_causal_mechanisms(causal_model, data)

  for node in causal_model.graph.nodes:
    predecessors = list(causal_model.graph.predecessors(node))
    if len(predecessors) == 0:
      causal_model.set_causal_mechanism(node, gcm.EmpiricalDistribution())
    elif 'latency' in node:
      is_concurrent_node = any(node == api + "_latency" for api in concurrent_apis)
      if is_concurrent_node:
        latency_col_idx = [i for i, p in enumerate(predecessors) if p.endswith("_latency")]
        causal_model.set_causal_mechanism(
          node, gcm.AdditiveNoiseModel(MaxPredictionModel(latency_col_idx))
        )
      else:
        # Use a linear regressor for other nodes
        causal_model.set_causal_mechanism(node, gcm.AdditiveNoiseModel(gcm.ml.create_linear_regressor()))

  # Fit causal model
  gcm.fit(causal_model, data)
  return causal_model

def get_params(api, causal_model, data, is_concurrent, quantile_points):
  params = {"name": api, "predecessors": []}
  target_outcome = api + "_latency"
  mechanism = causal_model.causal_mechanism(target_outcome)
  parents = list(causal_model.graph.predecessors(target_outcome))
  inputs = data[parents].to_numpy()
  actual = data[target_outcome].to_numpy()
  actual = actual.reshape((actual.shape[0], 1))

  if len(parents) == 1:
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
      if parent.endswith("_latency"):
        params["predecessors"].append({"name": parent, "coeff": 1.0})
      else:
        params["predecessors"].append({"name": parent, "coeff": 0.0})

    params["intercept"] = mechanism.prediction_model.intercept_

    predicted = mechanism.draw_samples(inputs)
    residuals = actual - predicted
    mu_err, sigma_err = stats.norm.fit(residuals)
    params["err_mean"] = mu_err
    params["err_stddev"] = sigma_err
    params["quantiles"] = quantiles(residuals.flatten(), quantile_points)

    return params

  else:
    # linear_reg branch
    params["model"] = "linear_reg"
    coefs = mechanism.prediction_model.sklearn_model.coef_
    intercept = mechanism.prediction_model.sklearn_model.intercept_
    for i, parent in enumerate(parents):
      params["predecessors"].append({"name": parent, "coeff": coefs[i]})
    params["intercept"] = intercept

    predicted = mechanism.draw_samples(inputs)
    residuals = actual - predicted
    mu_err, sigma_err = stats.norm.fit(residuals)
    params["err_mean"] = mu_err
    params["err_stddev"] = sigma_err
    params["quantiles"] = quantiles(residuals.flatten(), quantile_points)

    return params

def needs_causal_fit(rows, parents, min_samples):
  """Whether fitting a causal model for an API would tell us anything.

  Three ways it would not. An API with no outcalls has only its own '_called'
  node feeding its latency, and there is nothing to regress against - get_params
  returns its observed distribution whatever the fit produced. DoWhy chooses a
  mechanism by five-fold cross-validation, so fewer rows than folds raises
  outright. And a regression against more parents than rows is underdetermined:
  it returns coefficients without complaining, but they carry no information.

  Real trace sets have a long tail of rarely-called APIs, so all three are the
  common case rather than edge ones.
  """
  return parents > 1 and rows >= min_samples and rows > parents

def observed_params(api, data, quantile_points):
  """The API's own latency distribution, with no causal model behind it.

  What an API gets when the traces do not contain enough of it to fit against
  its callees. The generated service samples its work from what those traces
  showed instead of predicting it, which is the same "normal" model an API with
  a single parent already uses.
  """
  actual = data[api + "_latency"].to_numpy()
  mu, sigma = stats.norm.fit(actual)
  return {
    "name": api,
    "predecessors": [],
    "model": "normal",
    "mean": float(mu),
    "stderr": float(sigma),
    "quantiles": quantiles(actual, quantile_points),
  }

def main():
  args = parse_args()

  data, overheads = clean_data(args.causal_data)

  services_info = {}
  fitted = 0
  fell_back = []
  graphs, concurrent_apis = parse_causal_graphs(args.topology)
  for _, val in graphs.items():
    graph = val["graph"]
    service_name = val["service"]
    api_name = val["api"]
    api_called = api_name + "_called"
    filtered_data = data[data[api_called] != 0]

    parents = len({src for src, dst in graph if dst == api_name + "_latency"})
    if not needs_causal_fit(len(filtered_data), parents, args.min_samples):
      fell_back.append((api_name, len(filtered_data), parents))
      params = observed_params(api_name, filtered_data, args.quantile_points)
      services_info.setdefault(service_name, {})[api_name] = params
      continue

    # Fit the graphical model to the data
    causal_model = fit_model(graph, filtered_data, concurrent_apis)
    is_concurrent = api_name in concurrent_apis
    fitted += 1

    # For now just look at noise for latency outcomes
    params = get_params(api_name, causal_model, filtered_data, is_concurrent, args.quantile_points)

    if service_name not in services_info:
      apis = {}
      apis[api_name] = params
      services_info[service_name] = apis
    else:
      services_info[service_name][api_name] = params

  if fell_back:
    print(f"fitted {fitted} APIs; {len(fell_back)} use their observed latency instead (no outcalls, or too few traces to regress against)")
    for api, rows, parents in sorted(fell_back, key=lambda x: x[1])[:10]:
      print(f"  {api}: {rows} rows, {parents} parents")
    if len(fell_back) > 10:
      print(f"  ... and {len(fell_back) - 10} more")

  # Parse services info into data format to be consumed by Go
  gcm_params = {"services": [], "overheads": fit_overheads(overheads, args.quantile_points)}
  for service_name, apis in services_info.items():
    service = {"name": service_name, "apis": []}
    for api_name, params in apis.items():
      service["apis"].append(params)

    gcm_params["services"].append(service)

  with open(args.out, "w") as f:
    json.dump(gcm_params, f, indent=4)

if __name__ == "__main__":
  main()