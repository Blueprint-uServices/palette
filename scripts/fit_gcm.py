import argparse
import networkx as nx
import pandas as pd
import json
import dowhy.gcm as gcm
import scipy.stats as stats

def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, required=True, help="Path to causal data csv file")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, required=True, help="Path and name of where to save the output")
  parser.add_argument('--mechanism', type=str, required=True, help="Mechanism to use for Causal Model")

  return parser.parse_args()

def drop_outliers_iqr(df):
  # Compute Q1, Q3, and IQR for each column
  Q1 = df.quantile(0.25)
  Q3 = df.quantile(0.75)
  IQR = Q3 - Q1

  # Build a boolean mask that is True for rows to keep
  mask = ~((df < (Q1 - 1.5 * IQR)) | (df > (Q3 + 1.5 * IQR))).any(axis=1)

  return df[mask]

def clean_data(fname):
  df = pd.read_csv(fname)

  # Drop trace id column
  df = df.drop(["trace_id"], axis=1)

  #df = drop_outliers_iqr(df)
  
  # Filter out the parent api from the col name
  df.columns = [col.split('-')[0] for col in df.columns]
  
  # Add the columns indicating an api was called
  original_cols = df.columns
  for col in original_cols:
    df[f"{col}_called"] = df[col].notna().astype(int)

  # Rename other columns to latency
  rename_map = {col: f"{col}_latency" for col in original_cols}
  df.rename(columns=rename_map, inplace=True)
  
  # Set cells with no value to 0 because graphical causal model
  # needs numerical data
  df.fillna(0, inplace=True)

  df.to_csv("output.csv", index=False)
  return df

def parse_causal_graphs(fname):
  graphs = {}
  with open(fname, 'r') as f:
    data =  json.load(f)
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
              pair = (node_name, link_name)
              pairs.append(pair)

        graphs[api["id"]] = {"graph": pairs, "service": service["name"], "api": api["id"]}

  return graphs

def fit_model(graph, data, mechanism):
  causal_model = gcm.StructuralCausalModel(nx.DiGraph(graph))
  gcm.auto.assign_causal_mechanisms(causal_model, data)
  
  for node in causal_model.graph.nodes:
    predecessors = list(causal_model.graph.predecessors(node))
    if len(predecessors) == 0:
      causal_model.set_causal_mechanism(node, gcm.EmpiricalDistribution())
    elif 'latency' in node:
      # Use a gaussian process regressor for other nodes
      if mechanism == "gp":
        causal_model.set_causal_mechanism(node, gcm.AdditiveNoiseModel(gcm.ml.create_gaussian_process_regressor()))
      # Use a random forest regressor for other nodes
      elif mechanism == "rf":
        causal_model.set_causal_mechanism(node, gcm.AdditiveNoiseModel(gcm.ml.create_random_forest_regressor()))
      # Use a linear regressor for other nodes
      else:
        causal_model.set_causal_mechanism(node, gcm.AdditiveNoiseModel(gcm.ml.create_linear_regressor()))

  # Fit causal model
  gcm.fit(causal_model, data)
  return causal_model

def get_params(api, causal_model, data):
  params = {"name": api, "predecessors": []}
  target_outcome = api + "_latency"
  mechanism = causal_model.causal_mechanism(target_outcome)
  parents = list(causal_model.graph.predecessors(target_outcome))
  inputs = data[parents].to_numpy()
  actual = data[target_outcome].to_numpy()
  actual = actual.reshape((actual.shape[0], 1))

  if len(parents) == 1:
    # If it's a leaf service just get the normal distribution
    params["model"] = "normal"
    mu_model, sigma_model = stats.norm.fit(actual)
    params["mean"] = mu_model
    params["stderr"] = sigma_model
  else:
    # If linear regression extract coefficients and intercept for each predecessor
    params["model"] = "linear_reg"
    coefs = mechanism.prediction_model.sklearn_model.coef_
    intercept = mechanism.prediction_model.sklearn_model.intercept_ 
    
    for i, parent in enumerate(parents):
      predecessor = {"name": parent, "coeff": coefs[i]}
      params["predecessors"].append(predecessor)
    params["intercept"] = intercept

    # Extract residuals by getting samples conditioned on parents
    predicted = mechanism.draw_samples(inputs)
    residuals = actual - predicted
    # Fit error to normal distribution
    mu_err, sigma_err = stats.norm.fit(residuals)
    params["err_mean"] = mu_err
    params["err_stddev"] = sigma_err

  return params

def main():
  args = parse_args()
  
  data = clean_data(args.causal_data)

  services_info = {}
  graphs = parse_causal_graphs(args.topology)
  for _, val in graphs.items():
    graph = val["graph"]
    service_name = val["service"]
    api_name = val["api"]
    api_called = api_name + "_called"
    filtered_data = data[data[api_called] != 0]

    # Fit the graphical model to the data
    causal_model = fit_model(graph, filtered_data, args.mechanism)

    # For now just look at noise for latency outcomes
    params = get_params(api_name, causal_model, filtered_data)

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