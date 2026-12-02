"""The state-level fit: per API, its start and one model per PFA state, from --state_data."""
import json
import networkx as nx
import pandas as pd
import dowhy.gcm as gcm
from dowhy.graph import get_ordered_predecessors

from .common import quantiles, fit_overheads
from .models import ConcurrentShareModel, PartlyFixedLinearModel
from .transitions import fit_transitions
from .chain_terms import chain_context, chain_terms
from .request_level import request_levels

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
  parents = get_ordered_predecessors(scm.graph, target)
  mechanism = scm.causal_mechanism(target)
  if isinstance(mechanism, ConcurrentShareModel):
    noise = mechanism.shares
    params = {"model": "concurrent_share",
              "predecessors": [{"name": p, "coeff": 1.0} for p in parents],
              "intercept": 0.0}
  else:
    model = mechanism.prediction_model
    noise = frame[target].to_numpy() - model.predict(frame[parents].to_numpy()).reshape(-1)
    params = {"model": "linear_reg",
              "predecessors": [{"name": p, "coeff": float(c)} for p, c in zip(parents, model.coef_)],
              "intercept": model.intercept_}
  params["err_mean"] = float(noise.mean())
  params["err_stddev"] = float(noise.std())
  params["quantiles"] = quantiles(noise, quantile_points)
  return params

# Visits a state or start needs before any of its coefficients are learned;
# below it the mechanism is the structural Σ of its parents.
MIN_FIT_VISITS = 20
# Visits in which a parent must be non-zero before its coefficient is learned.
# A start's parents include every state of its API, and a state seen in only a
# few invocations leaves its coefficient to those few rows, where the
# regression can trade it against the other states visited there.
MIN_COEF_VISITS = 5

def build_scm(edges, target, frame, concurrent):
  graph = nx.DiGraph(edges)
  scm = gcm.StructuralCausalModel(graph)
  parents = get_ordered_predecessors(graph, target)
  for p in parents:
    scm.set_causal_mechanism(p, gcm.EmpiricalDistribution())
  if concurrent:
    scm.set_causal_mechanism(target, ConcurrentShareModel())
  else:
    learn = [len(frame) >= MIN_FIT_VISITS and (frame[p] != 0).sum() >= MIN_COEF_VISITS for p in parents]
    scm.set_causal_mechanism(target, gcm.AdditiveNoiseModel(PartlyFixedLinearModel(learn)))
  # a KeyError here means the graph and the data disagree on a node name
  gcm.fit(scm, frame[list(graph.nodes)])
  return scm

def fit_state(rows, edges, concurrent, quantile_points):
  # one row per visit; a state's id fixes its exact set of calls, so no NaNs
  frame = rows.pivot(index=["trace", "span"], columns="column", values="value")
  scm = build_scm(edges, "__cost", frame, concurrent)
  return mechanism_params(scm, "__cost", frame, quantile_points)

def fit_start(rows, api, edges, quantile_points, context, slow, held_out, chain_execs):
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
    params = {"model": "normal", "mean": float(values.mean()), "stderr": float(values.std()), "quantiles": quantiles(values, quantile_points)}
    if chain_execs:
      params.update(chain_terms(values, list(frame.index), context, quantile_points, slow, held_out) or {})
    return params

  scm = build_scm(edges, target, frame, concurrent=False)
  params = mechanism_params(scm, target, frame, quantile_points)
  values = frame[local_exec].to_numpy()
  params["local_exec"] = {"model": "normal", "mean": float(values.mean()), "stderr": float(values.std()), "quantiles": quantiles(values, quantile_points)}
  if chain_execs:
    params["local_exec"].update(chain_terms(values, list(frame.index), context, quantile_points, slow, held_out) or {})
  return params

def fit_state_level(args):
  df = pd.read_csv(args.state_data, dtype={"trace": str, "span": str})
  is_overhead = df.column.str.endswith("_overhead")
  overhead_rows, df = df[is_overhead], df[~is_overhead]
  graphs = parse_state_graphs(args.topology)
  # the request level's terms live in chain_terms
  chain_execs, request_level = args.chain_execs, args.chain_execs and args.request_level
  context = chain_context(df) if chain_execs else {}
  hops = overhead_rows if args.request_level_hops else None
  slow, held_out, slow_share = request_levels(df, context, hops) if request_level else ({}, {}, 0.0)
  by_service = {}
  for api, rows in df.groupby("api"):
    if api not in graphs:
      print("not in topology, skipped:", api)
      continue
    states = graphs[api]["states"]
    start_edges, _ = states["start"]
    entry = {"name": api, "start": fit_start(rows, api, start_edges, args.quantile_points, context, slow, held_out, chain_execs),
             "states": [], "transitions": fit_transitions(rows) if args.chain_transitions else []}
    for state, (edges, concurrent) in states.items():
      if state == "start":
        continue
      entry["states"].append({"name": state,
                              **fit_state(rows[rows.state == state], edges, concurrent, args.quantile_points)})
    by_service.setdefault(graphs[api]["service"], []).append(entry)

  observations = ((col[:-len("_overhead")], rows.value.to_numpy()) for col, rows in overhead_rows.groupby("column"))
  overheads = fit_overheads(observations, args.quantile_points)
  if hops is not None and slow_share:
    # a request's hops wait together: each callee's overhead in fast requests, and apart in slow ones
    slow_trace = {trace: level for (trace, _), level in slow.items()}
    for entry in overheads:
      rows = overhead_rows[overhead_rows.column == entry["name"] + "_overhead"]
      in_slow = rows.trace.map(slow_trace).fillna(0).to_numpy() > 0.5
      if in_slow.any() and (~in_slow).any():
        entry["quantiles"] = quantiles(rows.value[~in_slow], args.quantile_points)
        entry["slow_quantiles"] = quantiles(rows.value[in_slow], args.quantile_points)
  out = {"services": [{"name": s, "apis": apis} for s, apis in by_service.items()], "overheads": overheads}
  if slow_share:
    out["slow_share"] = slow_share
  with open(args.states_out, "w") as f:
    json.dump(out, f, indent=4)
