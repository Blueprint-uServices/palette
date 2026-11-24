"""Fitting helpers both levels use."""
import numpy as np

def quantiles(values, n=101):
  qs = np.linspace(0, 100, n)
  return [round(float(v), 6) for v in np.percentile(values, qs)]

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
