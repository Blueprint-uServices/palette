"""The state-level fit: per API, its start and one model per PFA state, from --state_data."""
import json
import networkx as nx
import numpy as np
import pandas as pd
import dowhy.gcm as gcm
from dowhy.graph import get_ordered_predecessors

from .common import quantiles, fit_overheads
from .models import MaxPredictionModel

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

def fit_state(rows, edges, concurrent, quantile_points):
  # one row per visit; a state's id fixes its exact set of calls, so no NaNs
  frame = rows.pivot(index=["trace", "span"], columns="column", values="value")
  scm = build_scm(edges, "__cost", frame, concurrent)
  return mechanism_params(scm, "__cost", frame, quantile_points)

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

  scm = build_scm(edges, target, frame, concurrent=False)
  params = mechanism_params(scm, target, frame, quantile_points)
  values = frame[local_exec].to_numpy()
  params["local_exec"] = {"model": "normal", "mean": float(values.mean()), "stderr": float(values.std()), "quantiles": quantiles(values, quantile_points)}
  return params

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
