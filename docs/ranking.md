# Ranking a snapshot

[Architecture](architecture.md) · [Policies and packages](packages.md) · [Local checks](../CONTRIBUTING.md#local-checks)

A strategy is an optional ranking method for one rule. It selects one eligible target from frozen facts. The journal still owns the send permit. A ranking never reserves capacity, triggers a retry or proves a charge.

## Preview

Save this JSON as `rank.json` and run `legato preview -file rank.json`. Both candidates are authorized. The projected occupancy of `north` makes `south` the first choice. Set `north.signals.active` to zero and run again to see priority decide.

```json
{
  "format": "legato/v1",
  "policy": {
    "id": "pilot",
    "rules": [{
      "id": "load",
      "when": "always",
      "attempts": 1,
      "order": ["strategy"],
      "strategy": {
        "mode": "weighted",
        "top_k": 1,
        "weights": {"priority": 1, "load": 2}
      }
    }]
  },
  "facts": {
    "delegated": true,
    "stream": false,
    "tools": false,
    "seed": "42",
    "candidates": [
      {"id":"north","domain":"one","cost":80,"priority":0,"signals":{"active":8,"capacity":10}},
      {"id":"south","domain":"two","cost":75,"priority":1,"signals":{"active":0,"capacity":10}}
    ]
  }
}
```

The example yields scores 1.4 and 2. The second run yields 3 and 2. Costs are maximum operator commitments in the existing site unit. The optional `rate` signal is a separate comparison ratio.

## Contract

Use `order: ["strategy"]` and `attempts: 1`. A strategy cannot combine with `max_affinity_premium` or `distinct_domain`. An ordinary rule with no strategy retains its original ordering and wire format. Unknown modes, unsupported combinations and invalid numbers fail validation. All numeric bounds below are inclusive. See the [typed declarations](../internal/policy/strategy.go).

* `{"mode":"least_loaded","prefer_rate":true}` first prefers lower known rates if at least two of them differ. Its remaining order is lower priority number, lower integer load percentage, then least recent use. With `prefer_rate` omitted or false it ignores rates. Only this mode accepts `prefer_rate`.
* `weighted` requires a positive `top_k` up to 256, a nonzero unsigned 64-bit `facts.seed` encoded as a decimal string, and at least one positive base weight. All ten weights default to zero and may range from 0 to 1,000,000. With `prefer_subscription` the subscription pool runs first. Each partition has its own score normalization, top K and copy of the seed.
* A soft preference can precede either ranking. `facts.previous` takes precedence over `facts.affinity`. Both identify movable preferences scoped and verified by the caller. A strict continuation must be restricted to its owner before ranking. A shared delegated identity does not establish ownership. In weighted mode `escape_error_rate` and `escape_ttft_ms` can suppress the early affinity preference when a measured value exceeds its threshold. Zero disables the corresponding threshold. The same bounds apply as to the measured values. The candidate still participates in ranking.
* With `weighted_affinity`, previous and affinity bonuses contribute to the score. In each top K the previous target, or otherwise the affinity target, moves to the front if present, even if its bonus is zero. That partition keeps the remaining score order. With no such hit, sample without replacement from the top K. If every ordinary choice fails the capacity check, a free preferred target outside K may still be chosen.

## Candidate signals

The host first applies all authorization and capability filters. Hard-excluded candidates stay in `facts.candidates` with `excluded` and do not affect the ranking. Every remaining candidate must have `signals`. An absent capacity observation or missing seed is a validation failure. A fully excluded or unavailable pool yields `stop: "no_eligible_target"` without a successor.

| Field | Meaning and limits |
|---|---|
| `active`, `capacity` | Explicit integer occupancy 0–1,000,000 and integer capacity 1–1,000,000. Occupancy at or above capacity always blocks a new selection. Site limits may be tighter. |
| `load_factor`, `waiting` | Integers 0–1,000,000. Load is the integer part of 100 × (active + waiting) / load_factor. Zero or absent load_factor uses capacity. Waiting defaults to zero. The least-loaded pass skips load at or above 100% except for a direct preference with a free slot. |
| `ordinal`, `last_used_ms` | Nonnegative integer tie order up to 1,000,000 and Unix milliseconds up to 9,000,000,000,000,000. Both default to zero, with zero time meaning never used. Remaining ties use ascending ordinal then target ID. |
| `subscription` | Boolean pool membership, false by default. |
| `error_rate`, `ttft_ms` | Error fraction 0–1 and first-token latency in milliseconds 0–10¹². Defaults are zero errors and unmeasured latency. |
| `reset_after_ms` | Remaining milliseconds up to 9,000,000,000,000,000. Zero means no active window. |
| `headroom`, `rate` | Optional remaining fraction 0–1 and comparison ratio 0–1,000,000. Missing differs from a measured zero. |

## Reading the trace

The [score calculation](../internal/policy/strategy_score.go) uses the following weighted sum. Values are computed on the hard-eligible partition, including occupied candidates.

| Weight | Multiplied value |
|---|---|
| `priority` | 1 for the smallest priority number, 0 for the largest, linearly interpolated. Equal values give 1. |
| `load` | 1 minus the load fraction capped at 1. |
| `queue` | 1 minus waiting divided by the largest queue length, using at least 1 as the divisor. |
| `error_rate` | 1 minus the observed error fraction. |
| `ttft` | Inverse linear normalization over positive latency samples. Missing or equal observations give 0.5. |
| `reset` | Inverse linear normalization over positive reset windows. Equal active windows give 1, absent windows give 0. |
| `quota_headroom` | The remaining fraction, default 0.5. |
| `upstream_cost` | For a known rate, compute 1 / (1 + rate / center), subtract 0.5 and multiply by the fraction of candidates with known rates. The center is the exponential of the median log-positive rate. Missing or invariant rates give zero adjustment. |
| `previous`, `affinity` | Each adds its weight for a matching movable preference when weighted affinity is enabled. |

Sort by descending score, then ascending priority number, load, waiting, ordinal and ID. Draw using xorshift64* with weights equal to the score minus the minimum top-K score plus one. Each draw removes the selected item. A nonzero cost adjustment enables a further score-ordered scan beyond K. The recorded seed is for reproducibility only.

`ranking` records the traversal, score and reason for each hard-eligible candidate. The least-loaded mode records score zero. `full`, `saturated` and `outside_top_k` are skipped. `ranked` and `overflow` are ordinary and extended choices. `previous`, `affinity` and `affinity_fallback` identify preferred choices. The authoritative prediction is `first`. No part of the list authorizes another send. Replay needs the recorded facts, including the original seed. To withdraw a strategy, bind an approved ordinary policy for new requests. Recorded decisions keep their original meaning.
