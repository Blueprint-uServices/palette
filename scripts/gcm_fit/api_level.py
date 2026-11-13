"""The API-level fit: one causal model per API, from --causal_data."""
import json
import networkx as nx
import pandas as pd
import dowhy.gcm as gcm
from dowhy.graph import get_ordered_predecessors
import scipy.stats as stats

from .common import quantiles, fit_overheads
from .models import MaxPredictionModel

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
