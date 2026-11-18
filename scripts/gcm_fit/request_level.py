"""Request level: whether a request is slow, read off the data as a 0/1 column per trace."""
import numpy as np
import pandas as pd

MIN_GROUP = 100        # invocations an (API, caller) group needs to be tested for two modes
MIN_MODE_SHARE = 0.05  # share each mode must hold
MIN_MODE_GAP = 2.0     # gap between the modes, in within-mode sd of log local exec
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
  if min(upper.mean(), 1 - upper.mean()) < MIN_MODE_SHARE or hi - lo < MIN_MODE_GAP * max(spread, 1e-9):
    return None
  return upper

def without_own(marks):
  """Per invocation: the share of its request's other marked invocations in their upper mode."""
  per_trace = marks.groupby(level="trace").agg(["sum", "size"])
  total = per_trace.reindex(marks.index.get_level_values("trace"))
  others = total["size"].to_numpy() - 1
  return pd.Series(np.where(others > 0, (total["sum"].to_numpy() - marks.to_numpy()) / np.maximum(others, 1), np.nan), index=marks.index)

def request_levels(rows, context):
  """(slow, held_out, share of requests slow): 0/1 per invocation (trace, span);
  held_out leaves out the invocation's own value. Empty when no groups agree."""
  start = rows[(rows.state == "start") & (rows.column == "__local_exec")].set_index(["trace", "span"])
  local = start.value
  group = start.api + " < " + pd.Series([context.get(k, ("", ""))[0] for k in start.index], index=start.index)

  marks = {}
  for g, values in local.groupby(group):
    if len(values) >= MIN_GROUP:
      upper = two_modes(values.to_numpy())
      if upper is not None:
        marks[g] = pd.Series(upper.astype(float), index=values.index)
  while marks:
    held = without_own(pd.concat(marks.values()))
    agree = {}
    for g, m in marks.items():
      other = held.reindex(m.index)
      seen = other.notna()
      mine, theirs = m[seen] > 0.5, other[seen] > 0.5
      if seen.sum() >= MIN_SHARED and mine.std() > 0 and theirs.std() > 0 and np.corrcoef(mine, theirs)[0, 1] >= MIN_AGREEMENT:
        agree[g] = m
    if len(agree) == len(marks):
      break
    marks = agree
  if not marks:
    return {}, {}, 0.0

  all_marks = pd.concat(marks.values())
  slow_trace = all_marks.groupby(level="trace").mean() > 0.5
  traces = local.index.get_level_values("trace")
  slow = pd.Series(traces.map(slow_trace), index=local.index).dropna().astype(float)
  held = pd.Series(traces.map(slow_trace), index=local.index).astype(float)
  own = without_own(all_marks)
  held.loc[own.index] = np.where(own.notna(), (own > 0.5).astype(float), np.nan)
  print(f"request level: {len(marks)} (API, caller) groups agree; {slow_trace.mean():.3f} of {len(slow_trace)} requests slow")
  return slow.to_dict(), held.dropna().to_dict(), float(slow_trace.mean())
