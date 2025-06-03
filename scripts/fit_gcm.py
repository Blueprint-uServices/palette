import argparse
import networkx as nx
import pandas as pd
import json
import dowhy.gcm as gcm

def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, required=True, help="Path to causal data csv file")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")

  return parser.parse_args()


def build_causal_graphs(fname):
  gcms = {}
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

        gcms[api["id"]] = pairs

  return gcms


def main():
  args = parse_args()
  df = pd.read_csv(args.causal_data)

  df = df.drop(["trace_id"], axis=1)
  
  df.columns = [col.split('-')[0] for col in df.columns]

  original_cols = df.columns
  for col in original_cols:
    df[f"{col}_called"] = df[col].notna().astype(int)

  rename_map = {col: f"{col}_latency" for col in original_cols}
  df.rename(columns=rename_map, inplace=True)

  df.fillna(0, inplace=True)
  df.to_csv('output.csv', index=False)

  gcms = build_causal_graphs(args.topology)
  foo_gcm = gcms["ServiceAServer_Foo"]
  causal_model = gcm.StructuralCausalModel(nx.DiGraph(foo_gcm))
  gcm.auto.assign_causal_mechanisms(causal_model, df)
  gcm.fit(causal_model, df)
  print(causal_model)


if __name__ == "__main__":
  main()