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
