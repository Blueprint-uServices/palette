"""Latent class: whether a request is slow, read off the data as a 0/1 column per trace."""
import numpy as np
import pandas as pd

MIN_GROUP = 100        # invocations an (API, caller) group needs to be tested for two modes
MIN_MODE_SHARE = 0.05  # share each mode must hold
# How clearly the two modes must stand apart: the distance between their centres,
# divided by how spread out the values are within a mode. 2 means the centres are
# at least twice as far apart as the values typically spread. (Measured on log values,
# so it compares how many times slower, not milliseconds.)
MIN_MODE_SEPARATION = 2.0
# A group's modes count for the request only if they agree with the other
# groups' this much (correlation), over at least this many shared requests.
MIN_AGREEMENT = 0.5
MIN_SHARED = 50

def two_modes(values):
  """Whether each value is in the upper of two well separated modes, or None."""
  x = np.log(values + 0.01)
  lo, hi = np.percentile(x, [10, 90])
  for _ in range(30):
    upper = np.abs(x - hi) < np.abs(x - lo)
    if upper.all() or not upper.any():
      return None
    lo, hi = x[~upper].mean(), x[upper].mean()
  spread = np.sqrt((x[~upper].var() * (~upper).sum() + x[upper].var() * upper.sum()) / len(x))
  if min(upper.mean(), 1 - upper.mean()) < MIN_MODE_SHARE or hi - lo < MIN_MODE_SEPARATION * max(spread, 1e-9):
    return None
  return upper

def without_own(marks):
  """Per invocation: the share of its request's other marked invocations in their upper mode."""
  per_trace = marks.groupby(level="trace").agg(["sum", "size"])
  total = per_trace.reindex(marks.index.get_level_values("trace"))
  others = total["size"].to_numpy() - 1
  return pd.Series(np.where(others > 0, (total["sum"].to_numpy() - marks.to_numpy()) / np.maximum(others, 1), np.nan), index=marks.index)

def latent_classes(rows, context, overheads=None):
  """Decides, for each request, whether it was slow.

  Each (API, caller) group's local execs are split into a fast and a slow mode
  (two_modes). Groups whose split doesn't agree with the other groups' are
  dropped, and a request is slow if most of its remaining values are in their
  slow mode.

  overheads: the *_overhead rows. If given, each (callee, caller) hop's network
  wait counts as a group too.

  Returns:
  - slow: per invocation (trace, span), 1 if its request is slow, else 0.
  - held_out: the same, but decided without that invocation's own value, so
    chain_terms can test the slow terms on values that didn't decide the class.
  - slow_shares: per request type (its entry API), the share of its requests
    that are slow. Requests no group reached count as fast, as they do in the
    overhead split and the slow terms. Types with no slow request are left out.
  All empty when no groups agree."""
  start = rows[(rows.state == "start") & (rows.column == "__local_exec")].set_index(["trace", "span"])
  local = start.value
  group = start.api + " < " + pd.Series([context.get(k, ("", ""))[0] for k in start.index], index=start.index)
  signals = list(local.groupby(group))
  if overheads is not None:
    for (column, caller), hops in overheads.groupby(["column", "api"]):
      # keyed apart from the caller's own invocation, which has a row per callee, and per call: an invocation can call the same callee more than once
      call = hops.groupby(["trace", "span"]).cumcount().astype(str)
      index = pd.MultiIndex.from_arrays([hops.trace, hops.span + "|" + column + "|" + call], names=["trace", "span"])
      signals.append((f"{column} < {caller}", pd.Series(hops.value.clip(lower=0).to_numpy(), index=index)))

  marks = {}
  for g, values in signals:
    if len(values) >= MIN_GROUP:
      upper = two_modes(values.to_numpy())
      if upper is not None:
        marks[g] = pd.Series(upper.astype(float), index=values.index)
  while marks:
    held = without_own(pd.concat(marks.values()))
    agreement = {}
    for g, m in marks.items():
      other = held.reindex(m.index)
      seen = other.notna()
      mine, theirs = m[seen] > 0.5, other[seen] > 0.5
      ok = seen.sum() >= MIN_SHARED and mine.std() > 0 and theirs.std() > 0
      agreement[g] = np.corrcoef(mine, theirs)[0, 1] if ok else -np.inf
    worst = min(agreement, key=agreement.get)
    if agreement[worst] >= MIN_AGREEMENT:
      break
    del marks[worst]  # one at a time: unrelated groups dilute the others' agreement until they are gone
  if not marks:
    return {}, {}, {}

  all_marks = pd.concat(marks.values())
  slow_trace = all_marks.groupby(level="trace").mean() > 0.5
  traces = local.index.get_level_values("trace")
  slow = pd.Series(traces.map(slow_trace), index=local.index).dropna().astype(float)
  held = pd.Series(traces.map(slow_trace), index=local.index).astype(float)
  own = without_own(all_marks)
  own = own[own.index.isin(local.index)]  # a hop's mark is no invocation of its own
  held.loc[own.index] = np.where(own.notna(), (own > 0.5).astype(float), np.nan)
  # a request's type is its entry API: the invocation without a caller
  roots = start.api[[context.get(k, ("", ""))[0] == "" for k in start.index]]
  entry = pd.Series(roots.to_numpy(), index=roots.index.get_level_values("trace"))
  entry = entry[~entry.index.duplicated()]
  is_slow = entry.index.to_series().map(slow_trace).astype(float).fillna(0.0).to_numpy()
  shares = pd.Series(is_slow, index=entry.index).groupby(entry).mean()
  slow_shares = {api: float(s) for api, s in shares.items() if s > 0}
  print(f"latent class: {len(marks)} groups agree ({', '.join(sorted(marks))}); slow share per request type: "
        + ", ".join(f"{api} {s:.3f} of {(entry == api).sum()}" for api, s in shares.items()))
  return slow.to_dict(), held.dropna().to_dict(), slow_shares
