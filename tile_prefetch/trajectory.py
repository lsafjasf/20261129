"""Synthetic head-motion trajectories for the simulation."""

from __future__ import annotations

import math

from .geometry import wrap_pi


def _times(duration_s: float, frame_interval_s: float = 1.0 / 60.0
           ) -> list[float]:
    steps = max(1, round(duration_s / frame_interval_s))
    return [frame_index * frame_interval_s
            for frame_index in range(steps + 1)]


def stationary(duration_s: float = 3.0,
               yaw: float = 0.0) -> list[tuple[float, float, float]]:
    return [(time_s, yaw, 0.0) for time_s in _times(duration_s)]


def constant_pan(duration_s: float = 3.0,
                 speed_rad_s: float = 0.8
                 ) -> list[tuple[float, float, float]]:
    return [(time_s, wrap_pi(speed_rad_s * time_s), 0.0)
            for time_s in _times(duration_s)]


def fast_flick(duration_s: float = 2.0,
               flick_angle: float = math.radians(120.0),
               flick_start_s: float = 0.5,
               flick_duration_s: float = 0.25
               ) -> list[tuple[float, float, float]]:
    """Quick head turn with smoothstep acceleration/deceleration."""
    trajectory = []
    for time_s in _times(duration_s):
        if time_s <= flick_start_s:
            yaw = 0.0
        elif time_s >= flick_start_s + flick_duration_s:
            yaw = flick_angle
        else:
            progress = (time_s - flick_start_s) / flick_duration_s
            smooth = progress * progress * (3.0 - 2.0 * progress)
            yaw = flick_angle * smooth
        trajectory.append((time_s, wrap_pi(yaw), 0.0))
    return trajectory


def pan_then_hard_stop(duration_s: float = 4.0,
                       speed_rad_s: float = 2.5,
                       stop_time_s: float = 2.0
                       ) -> list[tuple[float, float, float]]:
    """Constant pan that halts instantly — the unlimited-lookahead trap."""
    trajectory = []
    for time_s in _times(duration_s):
        if time_s < stop_time_s:
            yaw = speed_rad_s * time_s
        else:
            yaw = speed_rad_s * stop_time_s
        trajectory.append((time_s, wrap_pi(yaw), 0.0))
    return trajectory


def mixed(duration_s: float = 8.0
          ) -> list[tuple[float, float, float]]:
    """Still -> pan -> flick -> hard stop, with pitch excursions."""
    times = _times(duration_s)
    trajectory = []
    for time_s in times:
        yaw = 0.0
        pitch = 0.0
        if time_s < 2.0:
            yaw, pitch = 0.3, 0.05
        elif time_s < 4.0:
            yaw = 0.3 + 1.2 * (time_s - 2.0)
            pitch = 0.05 * math.sin(3.0 * time_s)
        elif time_s < 4.3:
            progress = (time_s - 4.0) / 0.3
            smooth = progress * progress * (3.0 - 2.0 * progress)
            yaw = 0.3 + 1.2 * 2.0 + math.radians(80.0) * smooth
        else:
            yaw = 0.3 + 1.2 * 2.0 + math.radians(80.0)
        trajectory.append((time_s, wrap_pi(yaw),
                           max(-math.pi / 2, min(math.pi / 2, pitch))))
    return trajectory
