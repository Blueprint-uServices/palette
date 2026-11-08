import argparse
import networkx as nx
import numpy as np
import pandas as pd
import json
import dowhy.gcm as gcm
from dowhy.graph import get_ordered_predecessors
from collections import defaultdict
from sklearn.linear_model import LinearRegression, LogisticRegression
from sklearn.mixture import GaussianMixture
import scipy.stats as stats


def parse_args():
  parser = argparse.ArgumentParser(usage="python fit_gcm --causal_data data.csv --topology topology.json")
  parser.add_argument('--causal_data', type=str, help="Path to causal data csv file (API-level fit)")
  parser.add_argument('--topology', type=str, required=True, help="Path to topology json file")
  parser.add_argument('--out', type=str, help="Where to save the API-level fit")
  parser.add_argument('--state_data', type=str, help="Path to per-state csv file (state-level fit)")
  parser.add_argument('--states_out', type=str, help="Where to save the state-level fit")
  parser.add_argument('--service_topology', type=str, help="Topology whose services group APIs for request class detection, when --topology has merged them (default: --topology)")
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
  # one row per visit; a state's id fixes its exact set of calls, so no NaNs.
  frame = rows.pivot(index=["trace", "span"], columns="column", values="value")
  parents = [u for u, _ in edges]
  if not concurrent:
    return structural_params(frame, "__cost", parents, False, quantile_points)
  # A state's window is the gap-free union of its calls, so its cost lies
  # between max(calls), all overlapping, and Σ calls, all in sequence. The
  # share r of the way between them is how sequentially the calls ran: a
  # property of the code's call order, so it holds when the calls slow down
  # together, where a stagger sampled on its own does not. The noise is r.
  mx = frame[parents].max(axis=1)
  spread = frame[parents].sum(axis=1) - mx
  r = ((frame["__cost"] - mx) / spread).where(spread > 1, 0).clip(0, 1).to_numpy()
  return {"model": "concurrent_share",
          "predecessors": [{"name": p, "coeff": 1.0} for p in parents],
          "intercept": 0.0,
          "err_mean": float(r.mean()),
          "err_stddev": float(r.std()),
          "quantiles": quantiles(r, quantile_points)}

# Transitions out of a state need this many observations, and at least two
# outcomes, before they are conditioned on the call chain.
MIN_TRANSITION_FIT = 10
# Inverse L2 strength of the transition models. Weak, because a calling
# context often fixes the next state outright, and strong regularisation turns
# a certain choice into a 94% one that compounds along the chain.
TRANSITION_C = 1000
END_STATE = "__end"
ANCESTOR = "__ancestor__"
CALLER = "__caller__"
# Invocations from one caller needed before that caller gets its own noise table.
MIN_CALLER_FIT = 30
# A request class needs its two clusters this far apart (Ashman's D, means
# apart over the pooled sd), and its smaller cluster this many requests.
CLASS_MIN_D = 2.0
MIN_CLASS_REQUESTS = 30
# µs. Noise values below it all count as no work, so ratios of near-zero
# values don't swamp a request's score.
CLASS_FLOOR = 100

def fit_transitions(rows):
  """Per PFA state: P(next state | which APIs are above in the call chain), as a
  multinomial logistic model on ancestor indicators. States the chain says
  nothing about are left out and keep their fixed PFA probabilities."""
  inv = ["trace", "span"]
  anc = rows[rows.column.str.startswith(ANCESTOR)]
  ancestors = anc.groupby(inv).column.agg(lambda c: frozenset(x[len(ANCESTOR):] for x in c)).to_dict()
  steps = rows[rows.column == "__step"].sort_values(inv + ["value"])
  paths = steps.groupby(inv).state.agg(list).to_dict()

  observed = defaultdict(list)  # state -> [(ancestors, next state)]
  for key in rows[(rows.state == "start") & (rows.column == "__latency")].set_index(inv).index:
    chain = ancestors.get(key, frozenset())
    prev = "start"
    for state in paths.get(key, []) + [END_STATE]:
      observed[prev].append((chain, state))
      prev = state

  models = []
  for state, obs in observed.items():
    labels = [nxt for _, nxt in obs]
    if len(set(labels)) < 2 or len(obs) < MIN_TRANSITION_FIT:
      continue
    vocab = sorted({u for chain, _ in obs for u in chain})
    X = np.array([[u in chain for u in vocab] for chain, _ in obs], dtype=float).reshape(len(obs), len(vocab))
    varies = X.std(axis=0) > 0
    if not varies.any():
      continue
    vocab, X = [u for u, v in zip(vocab, varies) if v], X[:, varies]
    clf = LogisticRegression(C=TRANSITION_C, max_iter=2000).fit(X, labels)
    if len(clf.classes_) == 2:
      # sklearn fits a single logit for two outcomes: the first outcome's is 0
      W = np.vstack([np.zeros(X.shape[1]), clf.coef_[0]])
      b = [0.0, float(clf.intercept_[0])]
    else:
      W, b = clf.coef_, [float(x) for x in clf.intercept_]
    used = np.abs(W).max(axis=0) > 1e-3
    if not used.any():
      continue
    models.append({"state": state, "next": [str(c) for c in clf.classes_], "intercept": b,
                   "indicators": [u for u, k in zip(vocab, used) if k],
                   "weights": [[float(w) for w, k in zip(row, used) if k] for row in W]})
  return models

def is_leaf(api, graphs):
  return [u for u, _ in graphs[api]["states"]["start"][0]] == [api + "_local_exec"]

def detect_class(df, graphs, service_of):
  """A request-wide regime: in some requests every API of one service runs slow
  together. Per service, a request scores the mean log ratio of its
  invocations' noise values (a leaf's latency, else its local exec) to the
  median for that API and caller. Where these scores form two clearly separated
  clusters, the slow one is request class 1. Returns (trace -> class, info) for
  the clearest such service, or (None, None)."""
  inv = ["trace", "span"]
  st = df[(df.state == "start") & df.api.isin(graphs)]
  v = st[st.column.isin(["__latency", "__local_exec"])].pivot(index=inv + ["api"], columns="column", values="value").reset_index()
  caller = st[st.column.str.startswith(CALLER)].set_index(inv).column.rename("caller")
  v = v.join(caller, on=inv)
  v["caller"] = v.caller.fillna("")
  leaf = v.api.map(lambda a: is_leaf(a, graphs))
  x = np.maximum(v["__latency"].where(leaf, v["__local_exec"]), CLASS_FLOOR)
  v["z"] = np.log(x / x.groupby([v.api, v.caller]).transform("median"))
  v["service"] = v.api.map(service_of)

  best = None
  for service, g in v.groupby("service"):
    score = g.groupby("trace").z.mean()
    if len(score) < 2 * MIN_CLASS_REQUESTS:
      continue
    X = score.to_numpy().reshape(-1, 1)
    gm = GaussianMixture(2, n_init=5, random_state=0).fit(X)
    m, sd, w = gm.means_.ravel(), np.sqrt(gm.covariances_.ravel()), gm.weights_
    D = abs(m[0] - m[1]) / np.sqrt((sd[0] ** 2 + sd[1] ** 2) / 2)
    if D < CLASS_MIN_D or w.min() * len(score) < MIN_CLASS_REQUESTS:
      continue
    if best is None or D > best[0]:
      slow = int(np.argmax(m))
      labels = pd.Series((gm.predict_proba(X)[:, slow] > 0.5).astype(int), index=score.index)
      best = (D, service, labels, float(np.exp(m[slow] - m[1 - slow])))

  if best is None:
    print("request class: none found")
    return None, None
  D, service, labels, ratio = best
  # A request's class is drawn where it enters, so each entry API gets the share
  # of its own requests in class 1. One whose requests don't reach the service
  # gets none: its requests stay unclassed and draw from the pooled tables,
  # as they were fitted.
  root_of = v[v.caller == ""].drop_duplicates("trace").set_index("trace").api
  per_entry = labels.groupby(root_of.reindex(labels.index)).agg(["mean", "size"])
  entry_p = {api: float(r["mean"]) for api, r in per_entry.iterrows() if r["size"] >= MIN_CLASS_REQUESTS}
  info = {"service": service, "p": float(labels.mean()), "entry_p": entry_p}
  print(f"request class: {service} slow in {info['p']:.3f} of {len(labels)} requests, D={D:.2f}, x{ratio:.2f} its usual noise")
  print(f"request class: per entry API {entry_p}")
  return labels, info

def fit_start(rows, api, edges, quantile_points, classes=None):
  inv = ["trace", "span"]
  local_exec, target = api + "_local_exec", api + "_latency"
  frame = (rows[rows.state == "start"].pivot(index=inv, columns="column", values="value")
           .rename(columns={"__local_exec": local_exec, "__latency": target}))
  caller_cols = [c for c in frame.columns if c.startswith(CALLER)]
  callers = frame[caller_cols].notna().idxmax(axis=1).where(frame[caller_cols].notna().any(axis=1)) if caller_cols else pd.Series(None, index=frame.index, dtype=object)
  costs = rows[(rows.column == "__cost") & (rows.state != "leaf")].pivot(index=inv, columns="state", values="value")
  costs.columns = [s + "__cost" for s in costs.columns]
  frame = frame.join(costs).fillna(0)  # 0 = state not visited in that invocation

  parents = [u for u, _ in edges]
  frame = frame.reindex(columns=parents + [target], fill_value=0)  # a pfa state never visited after pruning
  gap = frame[target] - frame[parents].sum(axis=1)
  print(f"{api}: identity gap mean={gap.mean():.1f} max|gap|={gap.abs().max():.1f}")

  # A leaf's work depends on who calls it, so each caller seen often enough gets
  # its own table, and the pooled one covers the rest
  def by_caller(values):
    return {c[len(CALLER):]: quantiles(g.to_numpy(), quantile_points)
            for c, g in values.groupby(callers) if len(g) >= MIN_CALLER_FIT}

  # And on the request's class: each class seen often enough gets its own
  # pooled and per-caller tables. Requests the detector could not label (they
  # never reached its service) stay in the pooled tables only.
  def tables(col):
    out = {"by_caller": by_caller(frame[col])}
    if classes is not None:
      cls = frame.index.get_level_values("trace").map(classes)
      out["by_class"] = {str(int(c)): {"quantiles": quantiles(g.to_numpy(), quantile_points), "by_caller": by_caller(g)}
                         for c, g in frame[col].groupby(np.asarray(cls)) if len(g) >= MIN_CALLER_FIT}
    return out

  if parents == [local_exec]:
    values = frame[target].to_numpy()
    return {"model": "normal", "mean": float(values.mean()), "stderr": float(values.std()), "quantiles": quantiles(values, quantile_points),
            **tables(target)}

  # latency = local_exec + Σ cost holds by construction. A regression on it
  # can only recover the 1s and 0s, or, wherever the data breaks the identity,
  # bend the coefficients to explain the break.
  params = structural_params(frame, target, parents, False, quantile_points)
  values = frame[local_exec].to_numpy()
  params["local_exec"] = {"model": "normal", "mean": float(values.mean()), "stderr": float(values.std()), "quantiles": quantiles(values, quantile_points),
                          **tables(local_exec)}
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
  grouping = parse_state_graphs(args.service_topology) if args.service_topology else graphs
  service_of = {api: g["service"] for api, g in grouping.items()}
  classes, class_info = detect_class(df, graphs, service_of)
  by_service = {}
  for api, rows in df.groupby("api"):
    if api not in graphs:
      print("not in topology, skipped:", api)
      continue
    states = graphs[api]["states"]
    start_edges, _ = states["start"]
    entry = {"name": api, "start": fit_start(rows, api, start_edges, args.quantile_points, classes), "states": [],
             "transitions": fit_transitions(rows)}
    for state, (edges, concurrent) in states.items():
      if state == "start":
        continue
      entry["states"].append({"name": state,
                              **fit_state(rows[rows.state == state], edges, concurrent, args.quantile_points)})
    by_service.setdefault(graphs[api]["service"], []).append(entry)

  observations = ((col[:-len("_overhead")], rows.value.to_numpy()) for col, rows in overhead_rows.groupby("column"))
  out = {"services": [{"name": s, "apis": apis} for s, apis in by_service.items()], "overheads": fit_overheads(observations, args.quantile_points),
         "class": class_info}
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