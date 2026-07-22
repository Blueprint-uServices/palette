# Causal Models Reference

Each API in the generated topology has its latency modeled by one of three
causal models. This document describes what each model means, when it's
used, and what the generated code looks like.

| Model            | Used when                            | Latency is modeled as                                        |
|------------------|--------------------------------------|--------------------------------------------------------------|
| `normal`         | The API makes no downstream calls    | A fixed distribution around the API's own latency            |
| `linear_reg`     | No concurrent downstream calls       | A weighted sum of the downstream calls' latencies            |
| `concurrent_max` | Downstream calls happen concurrently | The slowest downstream call's latency, plus a fixed baseline |

---

## 1. `normal`

**When it applies:** the API doesn't call any other services. Its latency
is just its own work time.

**What it means:** latency is sampled from a normal distribution fit
directly to how long this API has historically taken.

**Example — an API with no downstream calls:**
```go
sample_work := handler.work_SomeLeafAPI.Rand(ctx)
// drawn from N(mean, stderr)
```

---

## 2. `linear_reg`

**When it applies:** the API's downstream calls happen one after another,
or the API calls at most one of several possible services per request.

**What it means:** total latency is estimated as a weighted combination of
whichever downstream calls happened, plus a fixed baseline. Each downstream
call contributes roughly its own latency to the total (this matches how
serial calls actually behave) since the clock keeps running through each
one in turn.

**Example — an API that serially calls `downstream_1`, then sometimes
`downstream_2`:**
```go
val = 1.02*baggage.Get("downstream_1_latency") + 1.05*baggage.Get("downstream_2_latency")
val += intercept
```

If `downstream_2` wasn't called on a given request, its latency is 0, so
it contributes nothing to the total for that request.

---

## 3. `concurrent_max`

**When it applies:** the API fires multiple downstream calls at the same
time and waits for all of them before continuing.

**What it means:** total latency is dominated by whichever downstream call
happens to be the slowest(the others finish underneath it and add
nothing extra), plus a fixed baseline (termed as intercept) for the API's own work.

**Example — an API that concurrently calls `downstream_1`, `downstream_2`,
and `downstream_3`:**
```go
val = max(
    baggage.Get("downstream_1_latency"),
    baggage.Get("downstream_2_latency"),
    baggage.Get("downstream_3_latency"),
)
val += intercept
```

If one of the calls didn't happen on a given request, its latency is 0
and simply can't be the max, so it's correctly excluded from the result.

---

## How to read a model in the topology output

Every fitted API includes:

- `model` : one of `normal`, `linear_reg`, `concurrent_max`
- `predecessors` : the downstream calls this API's latency depends on,
  each with a weight (`coeff`). For `concurrent_max`, every downstream
  call has weight `1.0`, since each is an equal candidate for "the
  slowest call."
- `intercept` : the fixed baseline latency added on top of the downstream
  calls
- `err_mean` / `err_stddev` : how much natural variation to add around
  the prediction, so repeated calls don't all return exactly the same
  latency