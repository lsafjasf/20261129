"""Tile-based 360 player simulation with predictive prefetching."""

from __future__ import annotations

import math
from dataclasses import dataclass, field

from .geometry import (
    Viewport,
    ring_distance,
    tile_area_weight,
    tile_at,
)
from .metrics import FrameMetric, MetricsLog
from .orientation import OrientationTracker, Prediction
from .planner import PrefetchConfig, PrefetchPlan, PrefetchPlanner


@dataclass(frozen=True)
class PlayerConfig:
    fov_h: float = math.radians(90.0)
    fov_v: float = math.radians(90.0)
    frame_interval_s: float = 1.0 / 60.0
    network_latency_s: float = 0.12
    base_tile_bytes: int = 6_000
    high_quality_tile_bytes: int = 40_000
    prediction_horizon_s: float = 0.25
    max_in_flight: int = 128


@dataclass
class TileState:
    high_quality_ready_time: float | None = None
    base_ready_time: float | None = None
    in_flight_hq: bool = False
    in_flight_base: bool = False
    last_requested_time: float = -math.inf


class TilePlayer:
    """Drives the tracker, planner, simulated network and coverage ledger."""

    def __init__(self,
                 player_config: PlayerConfig | None = None,
                 prefetch_config: PrefetchConfig | None = None) -> None:
        self.config = player_config or PlayerConfig()
        self.planner = PrefetchPlanner(prefetch_config)
        self.tracker = OrientationTracker()
        self.metrics = MetricsLog()
        self._tiles: dict[tuple[int, int], TileState] = {}
        self._in_flight = 0
        self._deliveries: list[tuple[float, tuple[int, int], bool]] = []
        self.frame_index = -1

    def _state(self, tile: tuple[int, int]) -> TileState:
        state = self._tiles.get(tile)
        if state is None:
            state = TileState()
            self._tiles[tile] = state
        return state

    def _hq_available(self, tile: tuple[int, int], now_s: float) -> bool:
        ready = self._state(tile).high_quality_ready_time
        return ready is not None and ready <= now_s

    def _base_available(self, tile: tuple[int, int], now_s: float) -> bool:
        ready = self._state(tile).base_ready_time
        return ready is not None and ready <= now_s

    def _request(self, tile: tuple[int, int], now_s: float,
                 high_quality: bool) -> int:
        """Issue a simulated fetch; returns bytes charged this frame."""
        if self._in_flight >= self.config.max_in_flight:
            return 0
        state = self._state(tile)
        if high_quality:
            if state.high_quality_ready_time is not None or state.in_flight_hq:
                return 0
            state.in_flight_hq = True
            size = self.config.high_quality_tile_bytes
        else:
            if state.base_ready_time is not None or state.in_flight_base:
                return 0
            state.in_flight_base = True
            size = self.config.base_tile_bytes
        arrival = now_s + self.config.network_latency_s
        state.last_requested_time = now_s
        self._in_flight += 1
        self._deliveries.append((arrival, tile, high_quality))
        return size

    def _deliver_due(self, now_s: float) -> None:
        """Complete network requests whose latency has elapsed."""
        remaining = []
        for arrival, tile, high_quality in self._deliveries:
            if arrival > now_s:
                remaining.append((arrival, tile, high_quality))
                continue
            state = self._state(tile)
            if high_quality:
                state.in_flight_hq = False
                state.high_quality_ready_time = arrival
            else:
                state.in_flight_base = False
                state.base_ready_time = arrival
            self._in_flight = max(0, self._in_flight - 1)
        self._deliveries = remaining

    def _coverage(self, required: frozenset[tuple[int, int]],
                  now_s: float) -> tuple[float, float, int, int,
                                         list[tuple[int, int]]]:
        total_weight = sum(tile_area_weight(row)
                           for _, row in required) or 1.0
        hq_weight = 0.0
        base_weight = 0.0
        hq_count = 0
        fallback: list[tuple[int, int]] = []
        for tile in required:
            weight = tile_area_weight(tile[1])
            if self._hq_available(tile, now_s):
                hq_weight += weight
                base_weight += weight
                hq_count += 1
            elif self._base_available(tile, now_s):
                base_weight += weight
                fallback.append(tile)
        coverage = max(0.0, min(1.0, hq_weight / total_weight))
        base_coverage = max(0.0, min(1.0, base_weight / total_weight))
        return coverage, base_coverage, hq_count, len(fallback), fallback

    def step(self, time_s: float, yaw: float, pitch: float) -> FrameMetric:
        """Advance one rendered frame and return its metric record."""
        self.frame_index += 1
        now_s = time_s
        self.tracker.update(now_s, yaw, pitch)
        viewport = Viewport(yaw, pitch,
                            self.config.fov_h, self.config.fov_v)
        required = frozenset(viewport.required_tiles())
        prediction = self.tracker.predict(self.config.prediction_horizon_s)
        plan = self.planner.plan(yaw, pitch, prediction, required,
                                 self.config.prediction_horizon_s)
        return self._serve_frame(now_s, yaw, pitch, required, prediction,
                                 plan)

    def _serve_frame(self, now_s: float, yaw: float, pitch: float,
                     required: frozenset[tuple[int, int]],
                     prediction: Prediction,
                     plan: PrefetchPlan) -> FrameMetric:
        fetched_bytes = 0
        hq_bytes = 0
        base_bytes = 0
        fetched_tiles = 0
        hq_requested_this_frame: set[tuple[int, int]] = set()
        budget = self.planner.config.tiles_per_frame_budget

        # Required viewport tiles: reserve a cheap base representation first
        # (the mismatch fallback), then upgrade with high quality.
        for tile in sorted(required):
            if fetched_tiles >= budget:
                break
            state = self._state(tile)
            if (state.high_quality_ready_time is None
                    and state.base_ready_time is None
                    and not state.in_flight_hq
                    and not state.in_flight_base):
                charged = self._request(tile, now_s, high_quality=False)
                base_bytes += charged
                fetched_bytes += charged
                if charged:
                    fetched_tiles += 1

        # High-quality prefetch across the capped, predicted ring.
        for tile in sorted(plan.candidates):
            if fetched_tiles >= budget:
                break
            charged = self._request(tile, now_s, high_quality=True)
            hq_bytes += charged
            fetched_bytes += charged
            if charged:
                fetched_tiles += 1
                hq_requested_this_frame.add(tile)

        self._deliver_due(now_s)
        coverage, base_coverage, hq_count, fallback_count, fallback_tiles = \
            self._coverage(required, now_s)
        actual_center = tile_at(yaw, pitch)
        center_distance = ring_distance(
            actual_center[0], actual_center[1],
            plan.predicted_center[0], plan.predicted_center[1])
        mismatch = self.planner.mismatch_controller.observe(
            coverage, base_coverage, center_distance)

        extra_bytes, extra_tiles = self._extra_bandwidth(
            hq_requested_this_frame, required)
        return FrameMetric(
            frame=self.frame_index,
            time_s=now_s,
            yaw=yaw,
            pitch=pitch,
            predicted_yaw=prediction.yaw,
            predicted_pitch=prediction.pitch,
            yaw_velocity=prediction.yaw_velocity,
            pitch_velocity=prediction.pitch_velocity,
            speed=prediction.speed,
            prediction_horizon_s=plan.horizon_s,
            confidence=prediction.confidence,
            stopped=prediction.stopped,
            prefetch_radius=plan.radius,
            required_tiles=len(required),
            high_quality_tiles=hq_count,
            fallback_tiles=fallback_count,
            coverage=coverage,
            base_coverage=base_coverage,
            fetched_tiles=fetched_tiles,
            fetched_bytes=fetched_bytes,
            high_quality_bytes=hq_bytes,
            base_bytes=base_bytes,
            extra_bytes=extra_bytes,
            mismatched=mismatch,
            backoff_level=self.planner.mismatch_controller.backoff_level,
            extra_tiles=extra_tiles,
        )

    def _extra_bandwidth(self,
                         hq_requested: set[tuple[int, int]],
                         required: frozenset[tuple[int, int]]
                         ) -> tuple[int, list[str]]:
        """Bytes spent this frame on speculative HQ tiles outside the
        viewport — the overhead paid for prediction."""
        extra = 0
        names: list[str] = []
        for tile in hq_requested - required:
            state = self._state(tile)
            if state.high_quality_ready_time is None:
                extra += self.config.high_quality_tile_bytes
                names.append(f"{tile[0]},{tile[1]}")
        return extra, names

    def run(self, trajectory: list[tuple[float, float, float]]) -> MetricsLog:
        for time_s, yaw, pitch in trajectory:
            metric = self.step(time_s, yaw, pitch)
            self.metrics.record(metric)
        return self.metrics
