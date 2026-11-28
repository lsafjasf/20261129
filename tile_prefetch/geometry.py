"""Spherical geometry and tile-grid helpers.

The panorama is organised as a 32x16 tile grid in a 2:1 equirectangular
layout (the Equal Earth layout used by real players is approximated here;
only tile adjacency, horizontal wrapping and per-row area weights matter
for the prefetch simulation).
"""

from __future__ import annotations

import math
from dataclasses import dataclass

TILE_COLS = 32
TILE_ROWS = 16
TILE_WIDTH = 2.0 * math.pi / TILE_COLS
TILE_HEIGHT = math.pi / TILE_ROWS


def wrap_pi(angle: float) -> float:
    """Normalise an angle to the half-open interval (-pi, pi]."""
    wrapped = (angle + math.pi) % (2.0 * math.pi) - math.pi
    if wrapped == -math.pi:
        return math.pi
    return wrapped


def angle_diff(a: float, b: float) -> float:
    """Signed shortest-path difference a - b for two angles in radians."""
    return wrap_pi(a - b)


def angular_distance(a: float, b: float) -> float:
    return abs(angle_diff(a, b))


def great_circle_distance(yaw_a: float, pitch_a: float,
                          yaw_b: float, pitch_b: float) -> float:
    """Central angle between two yaw/pitch look directions."""
    d_yaw = angle_diff(yaw_a, yaw_b)
    pa = max(-math.pi / 2.0, min(math.pi / 2.0, pitch_a))
    pb = max(-math.pi / 2.0, min(math.pi / 2.0, pitch_b))
    cos_angle = (
        math.sin(pa) * math.sin(pb)
        + math.cos(pa) * math.cos(pb) * math.cos(d_yaw)
    )
    return math.acos(max(-1.0, min(1.0, cos_angle)))


def tile_at(yaw: float, pitch: float) -> tuple[int, int]:
    """Return the (col, row) tile containing a yaw/pitch direction."""
    col = int(math.floor((wrap_pi(yaw) + math.pi) / TILE_WIDTH)) % TILE_COLS
    clamped_pitch = max(-math.pi / 2.0, min(math.pi / 2.0, pitch))
    row = int(math.floor((clamped_pitch + math.pi / 2.0) / TILE_HEIGHT))
    row = min(TILE_ROWS - 1, max(0, row))
    return col, row


def tile_center(col: int, row: int) -> tuple[float, float]:
    yaw = -math.pi + (col + 0.5) * TILE_WIDTH
    pitch = -math.pi / 2.0 + (row + 0.5) * TILE_HEIGHT
    return yaw, pitch


def tile_area_weight(row: int) -> float:
    """Relative area of a tile in a given row (cosine of its latitude)."""
    _, pitch = tile_center(0, row)
    return max(0.0, math.cos(pitch))


def column_delta(col_a: int, col_b: int) -> int:
    """Shortest horizontal grid distance, honouring the seam wrap."""
    raw = abs(col_a - col_b)
    return min(raw, TILE_COLS - raw)


def ring_distance(col_a: int, row_a: int, col_b: int, row_b: int) -> int:
    """Chebyshev grid distance with horizontal wrap-around."""
    return max(column_delta(col_a, col_b), abs(row_a - row_b))


def tiles_within_radius(center_col: int, center_row: int,
                        radius: int) -> list[tuple[int, int]]:
    if radius < 0:
        return []
    result: list[tuple[int, int]] = []
    for row in range(max(0, center_row - radius),
                     min(TILE_ROWS, center_row + radius + 1)):
        for step in range(-radius, radius + 1):
            col = (center_col + step) % TILE_COLS
            result.append((col, row))
    return result


@dataclass(frozen=True)
class Viewport:
    yaw: float
    pitch: float
    fov_h: float
    fov_v: float

    def required_tiles(self) -> list[tuple[int, int]]:
        """Tiles whose centres fall inside the viewport plus a half-tile rim."""
        half_h = self.fov_h / 2.0 + TILE_WIDTH / 2.0
        half_v = self.fov_v / 2.0 + TILE_HEIGHT / 2.0
        tiles: list[tuple[int, int]] = []
        for row in range(TILE_ROWS):
            tile_yaw, tile_pitch = tile_center(0, row)
            if abs(tile_pitch - self.pitch) > half_v:
                continue
            for col in range(TILE_COLS):
                tile_yaw, _ = tile_center(col, row)
                if angular_distance(tile_yaw, self.yaw) <= half_h:
                    tiles.append((col, row))
        return tiles
