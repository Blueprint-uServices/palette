import argparse
import networkx as nx
import numpy as np
import pandas as pd
import json
import dowhy.gcm as gcm
import scipy.stats as stats

# Must match topology.CallLatencySuffix on the Go side.
CALL_LATENCY_SUFFIX = "_call_latency"

def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, required=True, help="Path to causal data csv file")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, required=True, help="Path and name of where to save the output")

  return parser.parse_args()

def clean_data(fname):
  df = pd.read_csv(fname)

  # Drop trace id column
  df = df.drop(["trace_id"], axis=1)

  # Filter out the parent api from the col name
  df.columns = [col.split('-')[0] for col in df.columns]

  # Columns already carrying the call-latency suffix hold a caller-observed
  # duration and are referenced by the causal graph under exactly that name, so
  # they are left alone. Only the plain per-operation columns get expanded into
  # a _called indicator and renamed to _latency; appending _latency to a
  # _call_latency column too would produce a name no graph ever asks for.
  base_cols = [col for col in df.columns if not col.endswith(CALL_LATENCY_SUFFIX)]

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
  return df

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
    # Sorted, because dowhy builds the training matrix with
    # get_ordered_predecessors (which sorts). latency_col_idx below indexes
    # columns of that matrix, so it has to agree with dowhy's ordering.
    predecessors = sorted(causal_model.graph.predecessors(node))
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

def get_params(api, causal_model, data, is_concurrent):
  params = {"name": api, "predecessors": []}
  target_outcome = api + "_latency"
  mechanism = causal_model.causal_mechanism(target_outcome)
  # Sorted, to match dowhy's get_ordered_predecessors, which is the column
  # order the mechanism was fitted against. Using the graph's own iteration
  # order instead silently pairs each fitted coefficient with the wrong parent
  # name, and feeds `inputs` to the model with its columns permuted - which
  # also makes the residuals below meaningless.
  parents = sorted(causal_model.graph.predecessors(target_outcome))
  inputs = data[parents].to_numpy()
  actual = data[target_outcome].to_numpy()
  actual = actual.reshape((actual.shape[0], 1))

  if len(parents) == 1:
    params["model"] = "normal"
    mu_model, sigma_model = stats.norm.fit(actual)
    params["mean"] = mu_model
    params["stderr"] = sigma_model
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

    # predict(), not draw_samples(): the latter adds a fresh draw of the noise
    # on top of the deterministic part, so the "residuals" would carry two
    # independent copies of the noise and their stddev would come out a factor
    # of sqrt(2) too wide.
    predicted = mechanism.prediction_model.predict(inputs)
    residuals = actual - predicted
    mu_err, sigma_err = stats.norm.fit(residuals)
    params["err_mean"] = mu_err
    params["err_stddev"] = sigma_err

    return params

  else:
    # linear_reg branch
    params["model"] = "linear_reg"
    coefs = mechanism.prediction_model.sklearn_model.coef_
    intercept = mechanism.prediction_model.sklearn_model.intercept_
    for i, parent in enumerate(parents):
      params["predecessors"].append({"name": parent, "coeff": coefs[i]})
    params["intercept"] = intercept

    # predict(), not draw_samples() - see the note in the concurrent branch.
    predicted = mechanism.prediction_model.predict(inputs)
    residuals = actual - predicted
    mu_err, sigma_err = stats.norm.fit(residuals)
    params["err_mean"] = mu_err
    params["err_stddev"] = sigma_err

    return params

def main():
  args = parse_args()
  
  data = clean_data(args.causal_data)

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
    params = get_params(api_name, causal_model, filtered_data, is_concurrent)

    if service_name not in services_info:
      apis = {}
      apis[api_name] = params
      services_info[service_name] = apis
    else:
      services_info[service_name][api_name] = params

  # Parse services info into data format to be consumed by Go
  gcm_params = {"services": []}
  for service_name, apis in services_info.items():
    service = {"name": service_name, "apis": []}
    for api_name, params in apis.items():
      service["apis"].append(params)

    gcm_params["services"].append(service)

  with open(args.out, "w") as f:
    json.dump(gcm_params, f, indent=4)

if __name__ == "__main__":
  main()