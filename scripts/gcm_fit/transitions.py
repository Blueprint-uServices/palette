"""Chain-conditioned transitions: per PFA state, the next state given which APIs are above in the call chain."""
from collections import defaultdict

import networkx as nx
import numpy as np
import pandas as pd
import dowhy.gcm as gcm
from dowhy.gcm.causal_models import PARENTS_DURING_FIT
from dowhy.graph import get_ordered_predecessors
from sklearn.linear_model import LogisticRegression
from sklearn.model_selection import GridSearchCV, GroupKFold

# Transitions out of a state need this many observations, and at least two
# outcomes, before they are conditioned on the call chain.
MIN_TRANSITION_FIT = 10
# Inverse L2 strengths a transition model may use. Each state picks its own
# by cross-validation, folds keeping a trace's visits together: a state whose
# next step the chain fixes outright picks a large C and stays deterministic,
# while one where the chain carries no signal picks a small C and stays close
# to its pooled probabilities instead of fitting noise.
TRANSITION_CS = [0.01, 0.1, 1, 10, 100, 1000]
TRANSITION_FOLDS = 3
# C for a state seen in too few traces to fold.
TRANSITION_C = 0.1
END_STATE = "__end"
ANCESTOR = "__ancestor__"
NEXT = "__next"

def held_out_log_likelihood(model, X, y):
  column = {c: i for i, c in enumerate(model.classes_)}
  P = model.predict_proba(X)
  p = [P[i, column[t]] if t in column else 0.0 for i, t in enumerate(y)]
  return float(np.mean(np.log(np.clip(p, 1e-6, 1))))

def transition_c(frame, groups):
  if len(set(groups)) < TRANSITION_FOLDS:
    return TRANSITION_C
  search = GridSearchCV(LogisticRegression(max_iter=2000), {"C": TRANSITION_CS},
                        cv=GroupKFold(TRANSITION_FOLDS), scoring=held_out_log_likelihood)
  search.fit(frame.drop(columns=NEXT).to_numpy(), frame[NEXT].to_numpy(), groups=groups)
  return search.best_params_["C"]

def transition_scm(obs):
  vocab = sorted({u for chain, _, _ in obs for u in chain})
  frame = pd.DataFrame([[float(u in chain) for u in vocab] for chain, _, _ in obs],
                       columns=[ANCESTOR + u for u in vocab], index=range(len(obs)))
  frame = frame.loc[:, frame.std() > 0]
  if frame.empty:
    return None
  frame[NEXT] = [nxt for _, nxt, _ in obs]
  scm = gcm.StructuralCausalModel(nx.DiGraph([(a, NEXT) for a in frame.columns[:-1]]))
  for a in frame.columns[:-1]:
    scm.set_causal_mechanism(a, gcm.EmpiricalDistribution())
  C = transition_c(frame, [trace for _, _, trace in obs])
  scm.set_causal_mechanism(NEXT, gcm.ClassifierFCM(
    gcm.ml.create_logistic_regression_classifier(C=C, max_iter=2000)))
  gcm.fit(scm, frame)
  return scm

def transition_observations(rows):
  inv = ["trace", "span"]
  anc = rows[rows.column.str.startswith(ANCESTOR)]
  ancestors = anc.groupby(inv).column.agg(lambda c: frozenset(x[len(ANCESTOR):] for x in c)).to_dict()
  steps = rows[rows.column == "__step"].sort_values(inv + ["value"])
  paths = steps.groupby(inv).state.agg(list).to_dict()
  observed = defaultdict(list)
  for key in rows[(rows.state == "start") & (rows.column == "__latency")].set_index(inv).index:
    chain = ancestors.get(key, frozenset())
    prev = "start"
    for state in paths.get(key, []) + [END_STATE]:
      observed[prev].append((chain, state, key[0]))
      prev = state
  return observed

def fit_transitions(rows):
  """Per PFA state: P(next state | which APIs are above in the call chain).
  States the chain says nothing about are left out and keep their fixed PFA
  probabilities."""
  models = []
  for state, obs in transition_observations(rows).items():
    if len({nxt for _, nxt, _ in obs}) < 2 or len(obs) < MIN_TRANSITION_FIT:
      continue
    scm = transition_scm(obs)
    params = transition_params(scm) if scm else None
    if params:
      models.append({"state": state, **params})
  return models

def transition_params(scm):
  clf = scm.causal_mechanism(NEXT).classifier_model.sklearn_model
  parents = get_ordered_predecessors(scm.graph, NEXT)
  # gcm.fit records the parent order it fitted the columns in; coef_ follows it
  assert parents == scm.graph.nodes[NEXT][PARENTS_DURING_FIT], (parents, scm.graph.nodes[NEXT][PARENTS_DURING_FIT])
  indicators = [p[len(ANCESTOR):] for p in parents]
  if len(clf.classes_) == 2:
    # sklearn fits a single logit for two outcomes: the first outcome's is 0
    W = np.vstack([np.zeros(len(indicators)), clf.coef_[0]])
    b = [0.0, float(clf.intercept_[0])]
  else:
    W, b = clf.coef_, [float(x) for x in clf.intercept_]
  used = np.abs(W).max(axis=0) > 1e-3
  if not used.any():
    return None
  return {"next": [str(c) for c in clf.classes_], "intercept": b,
          "indicators": [u for u, k in zip(indicators, used) if k],
          "weights": [[float(w) for w, k in zip(row, used) if k] for row in W]}
