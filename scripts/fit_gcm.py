"""
fit_gcm.py - Graphical Causal Model Fitting Script

This script fits Structural Causal Models (SCMs) to latency data extracted from distributed traces.
It enables runtime latency prediction in the Palette system by learning causal relationships
between API execution times.

Dependencies:
  - pandas: Data manipulation and processing
  - networkx: Graph structure for causal DAGs
  - DoWhy: Causal inference library for model fitting
  - scipy: Statistical distribution fitting

Usage:
  python fit_gcm.py --causal_data <traced_latencies.csv> \
                    --topology <topology.json> \
                    --out <gcm_info.json>

Input:
  - causal_data: CSV file with traced API latencies (rows=requests, columns=APIs)
  - topology: JSON file with service topology including causal graph structure

Output:
  - JSON file with fitted GCM parameters (coefficients, intercepts, error distributions)
"""

import argparse
import networkx as nx
import pandas as pd
import json
import dowhy.gcm as gcm
import scipy.stats as stats

def parse_args():
  """Parse command-line arguments for the GCM fitting script."""
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, required=True, help="Path to causal data csv file")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, required=True, help="Path and name of where to save the output")

  return parser.parse_args()

def clean_data(fname):
  """
  Clean and prepare trace data for causal model fitting.

  Transforms raw trace CSV data into a format suitable for DoWhy:
  1. Removes trace IDs (not needed for modeling)
  2. Extracts API names from trace data (removes parent API info)
  3. Creates "called" indicators (binary columns for whether API was invoked)
  4. Renames latency columns with "_latency" suffix
  5. Fills missing values with 0 (APIs not called have 0 latency contribution)

  Args:
    fname: Path to CSV file with traced data

  Returns:
    pandas.DataFrame: Cleaned data ready for model fitting
  """
  df = pd.read_csv(fname)

  # Drop trace id column
  df = df.drop(["trace_id"], axis=1)
  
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
  """
  Extract causal graph structure from topology JSON.

  Parses the topology JSON to build causal DAGs (Directed Acyclic Graphs)
  for each API. The topology contains causal links between APIs that are
  used by DoWhy to fit the Structural Causal Model.

  Args:
    fname: Path to topology.json file

  Returns:
    dict: Mapping of API ID to causal graph information
      - graph: List of (source, target) node pairs forming the causal DAG
      - service: Name of the service
      - api: API identifier
  """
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

def fit_model(graph, data):
  """
  Fit a Structural Causal Model (SCM) to the data using DoWhy.

  Constructs and fits a causal model based on the provided graph structure:
  1. Creates a DAG from the graph structure
  2. Automatically assigns initial causal mechanisms
  3. For leaf nodes: Uses empirical distribution (no parents)
  4. For latency nodes with parents: Uses linear regression with additive noise
  5. Fits the model to the data

  Args:
    graph: List of (source, target) tuples forming the causal DAG
    data: DataFrame with latency observations

  Returns:
    DoWhy StructuralCausalModel: Fitted causal model
  """
  causal_model = gcm.StructuralCausalModel(nx.DiGraph(graph))
  gcm.auto.assign_causal_mechanisms(causal_model, data)
  
  for node in causal_model.graph.nodes:
    predecessors = list(causal_model.graph.predecessors(node))
    if len(predecessors) == 0:
      # Leaf nodes (no predecessors): Use empirical distribution
      causal_model.set_causal_mechanism(node, gcm.EmpiricalDistribution())
    elif 'latency' in node:
      # Latency nodes with predecessors: Use linear regression with additive noise
      causal_model.set_causal_mechanism(node, gcm.AdditiveNoiseModel(gcm.ml.create_linear_regressor()))

  # Fit causal model
  gcm.fit(causal_model, data)
  return causal_model

def get_params(api, causal_model, data):
  """
  Extract model parameters from a fitted causal mechanism.

  For leaf APIs (no predecessors):
    - Extracts mean and standard deviation of latency distribution
    - Model type: "normal"

  For APIs with predecessors:
    - Extracts linear regression coefficients and intercept
    - Each coefficient represents causal strength from predecessor
    - Computes residual distribution for error modeling
    - Model type: "linear_reg"

  Args:
    api: API name
    causal_model: DoWhy StructuralCausalModel that has been fitted
    data: DataFrame with observed data

  Returns:
    dict: GCM parameters including:
      - name: API name
      - model: "normal" or "linear_reg"
      - mean, stderr: For normal model
      - intercept: For linear_reg model
      - predecessors: List of {name, coeff} for linear_reg
      - err_mean, err_stddev: Error distribution for linear_reg
  """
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
  """Main entry point for GCM fitting.

  Orchestrates the complete workflow:
  1. Parse trace data and clean it for modeling
  2. Extract causal graph structure from topology
  3. For each API:
     - Filter data to only requests where API was called
     - Fit causal model to the data
     - Extract model parameters (coefficients, distributions)
  4. Aggregate results by service
  5. Output JSON file with GCM parameters for runtime use
  """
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
    causal_model = fit_model(graph, filtered_data)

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