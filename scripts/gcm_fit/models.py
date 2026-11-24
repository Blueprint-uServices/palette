"""Causal mechanisms DoWhy does not provide."""
import numpy as np
import dowhy.gcm as gcm
from sklearn.linear_model import LinearRegression, QuantileRegressor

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

class QuantileTermsModel(gcm.causal_mechanisms.ConditionalStochasticModel):
  """X = b0(u) + sum_j b_j(u) x_j, u ~ U(0,1), over 0/1 parents x_j: every
  quantile of X has its own linear equation, so a parent can change the whole
  shape of X's distribution, not only shift it. With the parents one-hot
  levels of a single variable the equation is a table per level, and the
  quantiles are read off directly; the same holds whenever the terms can fit
  every combination of parents seen; otherwise each is a quantile regression.
  B holds b_0..b_p (columns) at each grid point (rows)."""

  def __init__(self, grid):
    self.grid = np.asarray(grid, float)
    self.B = None

  def fit(self, X, Y):
    Y = np.ravel(Y).astype(float)
    X = np.asarray(X, float).reshape(len(Y), -1)
    if X.shape[1] == 0 or (X.sum(axis=1) <= 1).all():
      # a fold of the cross-validation can lack the base or a level
      inbase = X.sum(axis=1) == 0
      base = np.percentile(Y[inbase] if inbase.any() else Y, self.grid * 100)
      self.B = np.column_stack([base] + [np.percentile(Y[X[:, j] == 1], self.grid * 100) - base
                                         if X[:, j].any() else np.zeros_like(base)
                                         for j in range(X.shape[1])])
      return
    cells, cell = np.unique(X, axis=0, return_inverse=True)
    cell = np.ravel(cell)
    A = np.column_stack([np.ones(len(cells)), cells])
    if np.linalg.matrix_rank(A) == len(cells):
      # If the terms can represent every observed parent combination,
      # use each combination's empirical quantiles directly and solve for
      # the coefficients. Unidentifiable terms receive a minimum-norm split.
      Q = np.array([np.percentile(Y[cell == i], self.grid * 100) for i in range(len(cells))])
      self.B = np.linalg.lstsq(A, Q, rcond=None)[0].T
      return
    # Identical rows enter the quantile loss alike: one row each, weighted by
    # its count, gives the same solution with fewer constraints.
    XY, w = np.unique(np.column_stack([X, Y]), axis=0, return_counts=True)
    rows = []
    for u in np.clip(self.grid, 0.005, 0.995):
      m = QuantileRegressor(quantile=u, alpha=0, solver="highs").fit(XY[:, :-1], XY[:, -1], sample_weight=w)
      rows.append(np.concatenate([[m.intercept_], m.coef_]))
    self.B = np.array(rows)

  def quantiles(self, X):
    """Each row's quantiles on the grid, sorted where the terms cross."""
    X = np.asarray(X, float)
    if X.ndim == 1:
      X = X.reshape(-1, self.B.shape[1] - 1)
    return np.sort(self.B[:, 0] + X @ self.B[:, 1:].T, axis=1)

  def draw_samples(self, parent_samples):
    Q = self.quantiles(parent_samples)
    pos = np.random.uniform(0, len(self.grid) - 1, len(Q))
    i = np.minimum(pos.astype(int), len(self.grid) - 2)
    frac = pos - i
    rows = np.arange(len(Q))
    return (Q[rows, i] + frac * (Q[rows, i + 1] - Q[rows, i])).reshape(-1, 1)

  def clone(self):
    return QuantileTermsModel(self.grid)
