"""Causal mechanisms DoWhy does not provide."""
import numpy as np
import dowhy.gcm as gcm
from sklearn.linear_model import LinearRegression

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

class PartlyFixedLinearModel(gcm.ml.PredictionModel):
  """Linear mechanism Σ coef_j x_j + intercept that learns only the
  coefficients marked in learn. The others stay at 1, so where nothing can be
  learned it is the structural Σ parents with intercept 0."""

  def __init__(self, learn):
    self.learn = np.asarray(learn, bool)
    self.coef_ = np.ones(len(self.learn))
    self.intercept_ = 0.0

  def fit(self, X, Y):
    y = np.asarray(Y, float).reshape(-1)
    X = np.asarray(X, float).reshape(len(y), -1)
    if not self.learn.any():
      return
    fixed = X[:, ~self.learn].sum(axis=1)
    m = LinearRegression().fit(X[:, self.learn], y - fixed)
    self.coef_[self.learn] = m.coef_
    self.intercept_ = float(m.intercept_)

  def predict(self, X):
    X = np.asarray(X, float).reshape(-1, len(self.learn))
    return (X @ self.coef_ + self.intercept_).reshape(-1, 1)

  def clone(self):
    return PartlyFixedLinearModel(self.learn)

class ConcurrentShareModel(gcm.causal_mechanisms.ConditionalStochasticModel):
  """Mechanism for a concurrent state. Its window is the gap-free union of its
  calls, so its cost lies between max(calls), all overlapping, and Σ calls,
  all in sequence. The share r of the way between them is how sequentially
  the calls ran: a property of the code's call order, so it holds when the
  calls slow down together, where a stagger sampled on its own does not.
  cost = max + r (Σ - max), with r drawn from the shares seen in the data."""

  def __init__(self):
    self.shares = None

  @staticmethod
  def bounds(X):
    X = np.asarray(X, float)
    mx = X.max(axis=1)
    return mx, X.sum(axis=1) - mx

  def fit(self, X, Y):
    y = np.asarray(Y, float).reshape(-1)
    mx, spread = self.bounds(np.asarray(X, float).reshape(len(y), -1))
    with np.errstate(divide="ignore", invalid="ignore"):
      self.shares = np.clip(np.where(spread > 1, (y - mx) / spread, 0), 0, 1)

  def draw_samples(self, parent_samples):
    mx, spread = self.bounds(parent_samples)
    return (mx + np.random.choice(self.shares, len(mx)) * spread).reshape(-1, 1)

  def clone(self):
    return ConcurrentShareModel()
