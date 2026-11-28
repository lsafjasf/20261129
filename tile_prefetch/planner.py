"""Prefetch planning: predicted-radius fetching with a hard cap and fallback."""

from __future__ import annotations

from dataclasses import dataclass

from .geometry import (
    TILE_COLS,
    TILE_ROWS,
    ring_distance,
    tile_at,
    tiles_within_radius,
    wrap_pi,
    angle_diff,
)
from .orientation import Prediction


@dataclass(frozen=True)
class PrefetchConfig:
    base_radius: int = 1
    speed_radius_gain: float = 1.6      # radius ~ gain * speed (rad/s)
    max_prefetch_radius: int = 3        # hard cap, regardless of speed
    mismatch_coverage_threshold: float = 0.85
    max_backoff_level: int = 3
    backoff_horizon_factor: float = 0.5
    backoff_radius_decay: int = 1
    recover_frames: int = 4
    tiles_per_frame_budget: int = 120
    warmup_frames: int = 12
    base_mismatch_coverage: float = 0.6
    base_gate_enabled: bool = True
    mismatch_center_distance: int = 2
    max_lead_tiles: int = 3


@dataclass(frozen=True)
class PrefetchPlan:
    required_tiles: frozenset[tuple[int, int]]
    predicted_center: tuple[int, int]
    radius: int
    candidates: frozenset[tuple[int, int]]
    horizon_s: float
    backoff_level: int
    mismatch: bool


class MismatchController:
    """Escalates conservative prefetching after prediction misses, recovers
    automatically once coverage is healthy again."""

    def __init__(self, config: PrefetchConfig) -> None:
        self.config = config
        self.backoff_level = 0
        self._healthy_streak = 0
        self._observed_frames = 0

    def observe(self, coverage: float, base_coverage: float = 1.0,
                center_distance: int = 0, force: bool = False) -> bool:
        self._observed_frames += 1
        if force:
            mismatch = coverage < self.config.mismatch_coverage_threshold
        elif self._observed_frames <= self.config.warmup_frames:
            # During network warm-up nothing can have arrived yet; that is
            # not a prediction failure.
            mismatch = False
        else:
            # A real mismatch means the predicted center missed the actual
            # viewport AND tiles are under-covered. Fast motion through a
            # correctly-predicted path only has transient low coverage and
            # must not trigger backoff.
            center_missed = (
                center_distance >= self.config.mismatch_center_distance)
            under_covered = coverage < self.config.mismatch_coverage_threshold
            base_uncovered = (
                not self.config.base_gate_enabled
                or base_coverage < self.config.base_mismatch_coverage)
            mismatch = center_missed and under_covered and base_uncovered
        if mismatch:
            self.backoff_level = min(self.config.max_backoff_level,
                                     self.backoff_level + 1)
            self._healthy_streak = 0
        else:
            self._healthy_streak += 1
            if self._healthy_streak >= self.config.recover_frames:
                self.backoff_level = max(0, self.backoff_level - 1)
                self._healthy_streak = 0
        return mismatch


class PrefetchPlanner:
    def __init__(self, config: PrefetchConfig | None = None) -> None:
        self.config = config or PrefetchConfig()
        self.mismatch_controller = MismatchController(self.config)

    def _effective_horizon(self, base_horizon_s: float) -> float:
        factor = self.config.backoff_horizon_factor ** \
            self.mismatch_controller.backoff_level
        return base_horizon_s * factor

    def plan(self,
             current_yaw: float,
             current_pitch: float,
             prediction: Prediction,
             required_tiles: frozenset[tuple[int, int]],
             base_horizon_s: float) -> PrefetchPlan:
        cfg = self.config
        level = self.mismatch_controller.backoff_level
        horizon = self._effective_horizon(base_horizon_s)

        # Hard stop: never extrapolate, never grow the radius.
        if prediction.stopped:
            radius = cfg.base_radius
            center = tile_at(current_yaw, current_pitch)
        else:
            scaled = cfg.base_radius + int(
                round(cfg.speed_radius_gain * prediction.speed)
            )
            radius = min(cfg.max_prefetch_radius, scaled)
            radius = max(cfg.base_radius,
                         radius - level * cfg.backoff_radius_decay)
            center = self._clamped_center(current_yaw, current_pitch,
                                          prediction)

        candidates = set(tiles_within_radius(*center, radius))
        # Required tiles are always requested even if the predicted center
        # drifted away from the true viewport.
        candidates.update(required_tiles)
        budget = cfg.tiles_per_frame_budget
        if len(candidates) > budget:
            candidates = self._apply_budget(
                candidates, center, required_tiles, budget)

        return PrefetchPlan(
            required_tiles=required_tiles,
            predicted_center=center,
            radius=radius,
            candidates=frozenset(candidates),
            horizon_s=horizon if not prediction.stopped else 0.0,
            backoff_level=level,
            mismatch=False,
        )

    def _clamped_center(self, current_yaw: float, current_pitch: float,
                        prediction: Prediction) -> tuple[int, int]:
        """Limit how far ahead of the current viewport a prediction may aim,
        so an overshoot cannot drag prefetching to the wrong hemisphere."""
        current_center = tile_at(current_yaw, current_pitch)
        predicted_center = tile_at(prediction.yaw, prediction.pitch)
        distance = ring_distance(current_center[0], current_center[1],
                                 predicted_center[0], predicted_center[1])
        if distance <= self.config.max_lead_tiles:
            return predicted_center
        cur_col, cur_row = current_center
        pred_col, pred_row = predicted_center
        signed_col = (pred_col - cur_col + TILE_COLS // 2) % TILE_COLS \
            - TILE_COLS // 2
        clamped_col_step = max(-self.config.max_lead_tiles,
                               min(self.config.max_lead_tiles, signed_col))
        clamped_row_step = max(-self.config.max_lead_tiles,
                               min(self.config.max_lead_tiles,
                                   pred_row - cur_row))
        return ((cur_col + clamped_col_step) % TILE_COLS,
                max(0, min(TILE_ROWS - 1, cur_row + clamped_row_step)))

    @staticmethod
    def _apply_budget(candidates: set[tuple[int, int]],
                      center: tuple[int, int],
                      required: frozenset[tuple[int, int]],
                      budget: int) -> set[tuple[int, int]]:
        ordered = sorted(
            candidates,
            key=lambda tile: (
                tile not in required,
                ring_distance(tile[0], tile[1], center[0], center[1]),
            ),
        )
        return set(ordered[:budget])


def prediction_error(current_yaw: float, prediction: Prediction) -> float:
    """Yaw prediction miss in radians (used in diagnostics)."""
    return abs(angle_diff(current_yaw, wrap_pi(prediction.yaw)))
