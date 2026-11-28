# Predictive Tile Prefetching for 360° Video

A dependency-free simulation of a tile-based panoramic player that fixes
"last-frame-only" prefetching: when the viewer turns their head quickly, the
player previously requested tiles around the previous orientation, so the new
viewport showed black blocks until reactive loads completed.

The player predicts short-term head motion, prefetches inside a bounded
radius, falls back to a base-quality safety net on prediction misses, and
records per-frame coverage and extra bandwidth.

## Mechanisms

### 1. Short-term angular-velocity prediction (`orientation.py`)

- Per-frame yaw/pitch rates feed an EMA velocity estimate (with a rate cap so
  telemetry spikes cannot corrupt it).
- `predict(horizon)` extrapolates the current orientation with exponential
  damping and a confidence factor derived from rate consistency; the horizon
  is hard capped (`max_prediction_horizon_s`, default 0.4 s).
- A zero-velocity update (ZUPT) latches the tracker to a hard stop after
  ~100 ms of near-zero motion and releases immediately when motion resumes.

### 2. Maximum prefetch radius (`planner.py`)

- Radius scales with angular speed:
  `radius = base_radius + round(gain * speed)` but never exceeds
  `max_prefetch_radius` (default 3 rings) regardless of speed.
- The predicted center is clamped in wrap-aware grid space
  (`max_lead_tiles`) so an overshoot cannot drag prefetching across the
  wrong hemisphere, including across the yaw seam.
- A per-frame tile budget (`tiles_per_frame_budget`, default 120) bounds
  base + high-quality requests together; required viewport tiles are
  prioritised over speculative ring tiles.

### 3. Mismatch detection and fallback (`planner.py`, `player.py`)

- A mismatch is only declared when the predicted center misses the actual
  viewport (`mismatch_center_distance`) **and** coverage is poor. Transient
  low coverage while moving through a correctly predicted path does not
  trigger backoff, and the network warm-up window is ignored.
- On mismatch the controller escalates up to `max_backoff_level`: the
  prediction horizon shrinks geometrically and the radius decays by one
  ring per level; healthy coverage for `recover_frames` frames steps it back
  down.
- Every required tile reserves a small base-quality representation first.
  When high-quality tiles miss, the viewport renders base tiles instead of
  black; `base_coverage` and `fallback_tiles` quantify the downgrade.

### 4. Hard-stop guarantee

While the ZUPT latch is active:

- the effective prediction horizon is forced to zero;
- the radius stays at `base_radius`;
- no new requests are issued for an already-cached viewport, so a stopped
  head never triggers unbounded look-ahead loading.

## Metrics (`metrics.py`)

Every rendered frame writes a `FrameMetric`, including:

- `coverage` / `base_coverage`: area-weighted (cosine latitude) fraction of
  the viewport served at high quality / at least base quality;
- `fetched_bytes`, split into `high_quality_bytes` and `base_bytes`;
- `extra_bytes`: bytes spent on speculative HQ tiles outside the actual
  viewport this frame, plus the tile ids in `extra_tiles`;
- velocity, confidence, horizon, radius, mismatch flag and backoff level.

Run-level summaries add mean/min coverage, total and extra-bandwidth ratio,
mismatch rate, fallback frames and stop frames.

## Layout

- `tile_prefetch/geometry.py` — 32×16 tile grid, seam wrap, viewport tiles.
- `tile_prefetch/orientation.py` — velocity estimation, ZUPT, prediction.
- `tile_prefetch/planner.py` — radius cap, budget, mismatch/backoff FSM.
- `tile_prefetch/player.py` — two-tier cache, latency simulation, ledger.
- `tile_prefetch/trajectory.py` — still/pan/flick/hard-stop/mixed scenarios.
- `tests/` — 31 `unittest` cases across geometry, orientation, planner, player.
- `scripts/run_demo.py` — runs every scenario and writes JSONL per-frame logs.

## Usage

```bash
python3 -m unittest discover -s tests
python3 scripts/run_demo.py          # writes artifacts/runs/*.jsonl
```

Example result on a fast pan (2 rad/s): predictive prefetching reaches
~0.91 mean high-quality coverage versus ~0.84 for a last-frame-only baseline,
with the extra bandwidth explicitly recorded per frame. On an extreme
120° flick, some black frames remain unavoidable at 120 ms latency, but the
base safety net limits them and the backoff controller prevents further
waste on the missed direction.
