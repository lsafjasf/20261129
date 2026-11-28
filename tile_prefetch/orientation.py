"""Head-orientation tracking and short-term angular velocity prediction."""

from __future__ import annotations

import math
from collections import deque
from dataclasses import dataclass

from .geometry import angle_diff, wrap_pi


@dataclass(frozen=True)
class OrientationSample:
    time_s: float
    yaw: float
    pitch: float


@dataclass(frozen=True)
class Prediction:
    yaw: float
    pitch: float
    yaw_velocity: float
    pitch_velocity: float
    speed: float
    confidence: float
    horizon_used_s: float
    stopped: bool


class OrientationTracker:
    """Estimates angular velocity and predicts where the viewer will look.

    Prediction is deliberately short term:
      * velocity is an EMA of per-frame angular rates;
      * a zero-velocity update (ZUPT) latches the tracker to a hard stop when
        motion stays below a threshold for a few frames;
      * the effective horizon is damped by confidence and hard capped, so a
        stopped head can never trigger unbounded look-ahead prefetching.
    """

    def __init__(self,
                 ema_alpha: float = 0.5,
                 stop_velocity_threshold: float = 0.12,
                 stop_confirm_time_s: float = 0.1,
                 max_prediction_horizon_s: float = 0.4,
                 velocity_cap: float = 12.0,
                 history_size: int = 8) -> None:
        self.ema_alpha = ema_alpha
        self.stop_velocity_threshold = stop_velocity_threshold
        self.stop_confirm_time_s = stop_confirm_time_s
        self.max_prediction_horizon_s = max_prediction_horizon_s
        self.velocity_cap = velocity_cap
        self._samples: deque[OrientationSample] = deque(maxlen=history_size)
        self._yaw_velocity = 0.0
        self._pitch_velocity = 0.0
        self._last_below_threshold_time: float | None = None
        self.stopped = False

    @property
    def speed(self) -> float:
        return math.hypot(self._yaw_velocity, self._pitch_velocity)

    def update(self, time_s: float, yaw: float, pitch: float) -> None:
        yaw = wrap_pi(yaw)
        pitch = max(-math.pi / 2.0, min(math.pi / 2.0, pitch))
        latest = OrientationSample(time_s, yaw, pitch)
        if self._samples:
            previous = self._samples[-1]
            dt = time_s - previous.time_s
            if dt > 0.0:
                raw_yaw_rate = angle_diff(yaw, previous.yaw) / dt
                raw_pitch_rate = (pitch - previous.pitch) / dt
                raw_rate = math.hypot(raw_yaw_rate, raw_pitch_rate)
                if raw_rate <= self.velocity_cap:
                    alpha = self.ema_alpha
                    self._yaw_velocity = (
                        (1.0 - alpha) * self._yaw_velocity
                        + alpha * raw_yaw_rate
                    )
                    self._pitch_velocity = (
                        (1.0 - alpha) * self._pitch_velocity
                        + alpha * raw_pitch_rate
                    )
        self._samples.append(latest)
        self._update_stop_state(time_s)

    def _update_stop_state(self, time_s: float) -> None:
        # ZUPT: latch only after a short streak of near-zero motion, and
        # release immediately once motion resumes.
        if self.speed <= self.stop_velocity_threshold:
            if self._last_below_threshold_time is None:
                self._last_below_threshold_time = time_s
            elif (time_s - self._last_below_threshold_time
                  >= self.stop_confirm_time_s):
                self.stopped = True
                self._yaw_velocity = 0.0
                self._pitch_velocity = 0.0
        else:
            self._last_below_threshold_time = None
            self.stopped = False

    def _confidence(self) -> float:
        if len(self._samples) < 2:
            return 0.0
        # Direction consistency between the last two per-frame rates.
        previous = self._samples[-2]
        latest = self._samples[-1]
        dt = latest.time_s - previous.time_s
        if dt <= 0.0:
            return 0.0
        instant_rate = math.hypot(
            angle_diff(latest.yaw, previous.yaw) / dt,
            (latest.pitch - previous.pitch) / dt,
        )
        if self.speed <= 1e-9:
            return 0.0
        consistency = max(0.0, min(1.0, instant_rate / self.speed))
        # Faster, sustained motion is more predictable; near-still motion
        # barely needs prediction anyway.
        speed_factor = min(1.0, self.speed / 1.5)
        return consistency * speed_factor

    def predict(self, horizon_s: float) -> Prediction:
        latest = self._samples[-1]
        if self.stopped or horizon_s <= 0.0:
            return Prediction(
                yaw=latest.yaw, pitch=latest.pitch,
                yaw_velocity=self._yaw_velocity,
                pitch_velocity=self._pitch_velocity,
                speed=self.speed, confidence=self._confidence(),
                horizon_used_s=0.0, stopped=self.stopped,
            )
        confidence = self._confidence()
        capped_horizon = min(horizon_s, self.max_prediction_horizon_s)
        # Exponential damping keeps the estimate conservative for short
        # horizons instead of blindly extrapolating at full velocity.
        damping = 1.0 - math.exp(-capped_horizon / 0.15)
        effective_horizon = capped_horizon * damping * confidence
        yaw_pred = wrap_pi(latest.yaw
                           + self._yaw_velocity * effective_horizon)
        pitch_pred = latest.pitch + self._pitch_velocity * effective_horizon
        pitch_pred = max(-math.pi / 2.0,
                         min(math.pi / 2.0, pitch_pred))
        return Prediction(
            yaw=yaw_pred, pitch=pitch_pred,
            yaw_velocity=self._yaw_velocity,
            pitch_velocity=self._pitch_velocity,
            speed=self.speed, confidence=confidence,
            horizon_used_s=effective_horizon, stopped=False,
        )

    def sample_age(self, now_s: float) -> float:
        if not self._samples:
            return math.inf
        return now_s - self._samples[-1].time_s
