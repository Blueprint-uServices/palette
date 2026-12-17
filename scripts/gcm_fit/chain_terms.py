"""Chain-dependent local exec: an API's local exec (or a leaf's latency) as a quantile equation over its caller and grandparent, and the request's latent class."""
import networkx as nx
import numpy as np
import pandas as pd
import dowhy.gcm as gcm
from dowhy.graph import get_ordered_predecessors
from sklearn.model_selection import GroupKFold

from .models import QuantileTermsModel
from .transitions import ANCESTOR

# A caller or grandparent needs this many invocations before it gets its own
# term in an API's local-exec equation; rarer ones stay in the base.
MIN_TERM = 30
# Grouped cross-validation decides, per API, whether grandparent terms earn
# their place next to the caller's, scoring by pinball loss on this grid.
TERM_CV_GRID = np.linspace(0.05, 0.95, 19)
TERM_FOLDS = 3
# Held-out loss the latent class's terms must save to be kept.
MIN_CLASS_GAIN = 0.02

def chain_context(rows):
  """Per invocation (trace, span): its caller and grandparent, the last two of
  its ancestors in chain order ("" where there is none)."""
  anc = rows[(rows.state == "start") & rows.column.str.startswith(ANCESTOR)]
  chains = anc.groupby(["trace", "span"], sort=False).column.agg(lambda c: [x[len(ANCESTOR):] for x in c])
  return {k: (c[-1] if c else "", c[-2] if len(c) > 1 else "") for k, c in chains.items()}

def level_columns(labels, back):
  """0/1 columns for the levels seen at least MIN_TERM times, the most common
  level left as the base; with the chain position each stands for."""
  counts = pd.Series(labels).value_counts()
  levels = [l for l in counts.index[1:] if counts[l] >= MIN_TERM and l != ""]
  X = np.array([[x == l for l in levels] for x in labels], float).reshape(len(labels), len(levels))
  return X, [(l, back, False) for l in levels]

def pinball(Q, y, grid):
  d = y[:, None] - Q
  return float(np.mean(np.maximum(grid * d, (grid - 1) * d)))

def slow_columns(X, terms, slow):
  """X plus a slow column and one per caller seen in a slow request."""
  cols, added = [slow], [("", 0, True)]
  for j, (api, back, _) in enumerate(terms):
    if back == 1 and (X[:, j] * slow).any():
      cols.append(X[:, j] * slow)
      added.append((api, back, True))
  return np.column_stack([X] + cols), terms + added

def held_out_loss(X, values, traces):
  loss = 0.0
  for tr, te in GroupKFold(TERM_FOLDS).split(values, values, traces):
    m = QuantileTermsModel(TERM_CV_GRID)
    m.fit(X[tr], values[tr])
    loss += pinball(m.quantiles(X[te]), values[te], TERM_CV_GRID)
  return loss

def chain_terms(values, keys, context, quantile_points, slow=None, held_out=None):
  """The local-exec (or a leaf's latency) equation over the invocation's caller
  and, where grouped cross-validation finds they help, grandparent and latent
  class: base quantiles and terms, or None when nothing has enough invocations
  to differ from the base. The base goes under its own key, so the pooled
  quantiles stay for a composite generated without the terms. held_out is the
  class read without the invocation's own value, for the cross-validation."""
  callers = [context.get(k, ("", ""))[0] for k in keys]
  gps = [context.get(k, ("", ""))[1] for k in keys]
  Xc, tc = level_columns(callers, 1)
  Xg, tg = level_columns(gps, 2)
  candidates = [(Xc, tc)]
  if tg:
    candidates.append((np.hstack([Xc, Xg]), tc + tg))
  traces = np.array([k[0] for k in keys])
  if len(candidates) > 1 and len(set(traces)) >= TERM_FOLDS:
    X, terms = min(candidates, key=lambda c: held_out_loss(c[0], values, traces))
  else:
    X, terms = candidates[0]
  if slow:
    held = np.array([held_out.get(k, np.nan) for k in keys])
    known = ~np.isnan(held)
    if min((held[known] == 1).sum(), (held[known] == 0).sum()) >= MIN_TERM and len(set(traces[known])) >= TERM_FOLDS:
      Xh, _ = slow_columns(X[known], terms, held[known])
      if held_out_loss(Xh, values[known], traces[known]) < (1 - MIN_CLASS_GAIN) * held_out_loss(X[known], values[known], traces[known]):
        X, terms = slow_columns(X, terms, np.array([slow.get(k, 0.0) for k in keys]))
  if not terms:
    return None
  # The equation as a DoWhy mechanism: one parent per term
  cols = [f"__back{b}__{a}" + ("__slow" if s else "") for a, b, s in terms]
  frame = pd.DataFrame(X, columns=cols)
  frame["__x"] = values
  scm = gcm.StructuralCausalModel(nx.DiGraph([(c, "__x") for c in cols]))
  for c in cols:
    scm.set_causal_mechanism(c, gcm.EmpiricalDistribution())
  scm.set_causal_mechanism("__x", QuantileTermsModel(np.linspace(0, 1, quantile_points)))
  gcm.fit(scm, frame)
  B = scm.causal_mechanism("__x").B
  order = {p: i for i, p in enumerate(get_ordered_predecessors(scm.graph, "__x"))}
  return {"base": [round(float(v), 6) for v in B[:, 0]],
          "terms": [{"api": a, "back": b, **({"slow": True} if s else {}), "quantiles": [round(float(v), 6) for v in B[:, 1 + order[c]]]}
                    for (a, b, s), c in zip(terms, cols)]}
