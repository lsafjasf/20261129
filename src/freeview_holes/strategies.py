"""Hole-filling policies compared by the demo."""

from __future__ import annotations

from dataclasses import dataclass

import numpy as np
from scipy.ndimage import distance_transform_edt

from .masks import HoleAnalysis
from .scene import Camera, SceneRender
from .warp import WarpedView


@dataclass
class StrategyResult:
    name: str
    rgb: np.ndarray
    valid: np.ndarray
    filled_mask: np.ndarray
    metadata: dict[str, float | str]


def _nearest_valid_fill(
    rgb: np.ndarray, valid: np.ndarray, target_mask: np.ndarray
) -> tuple[np.ndarray, np.ndarray]:
    output = rgb.copy()
    output_valid = valid.copy()
    if not np.any(target_mask):
        return output, output_valid
    if not np.any(valid):
        return output, output_valid
    nearest = distance_transform_edt(
        ~valid, return_distances=False, return_indices=True
    )
    rows, cols = nearest
    take = target_mask
    output[take] = rgb[rows[take], cols[take]]
    output_valid[take] = True
    return output, output_valid


def nearest_neighbor_strategy(
    warped: WarpedView, analysis: HoleAnalysis
) -> StrategyResult:
    output, valid = _nearest_valid_fill(warped.rgb, warped.valid, analysis.hole_mask)
    return StrategyResult(
        name="nearest_neighbor",
        rgb=output,
        valid=valid,
        filled_mask=analysis.hole_mask & valid,
        metadata={"rule": "nearest valid target pixel, depth ignored"},
    )


def _sample_source_rgb(
    world: np.ndarray, camera: Camera, render: SceneRender
) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
    u, v, expected_depth = camera.project(world)
    ui = np.rint(u).astype(np.int64)
    vi = np.rint(v).astype(np.int64)
    inside = (
        (ui >= 0)
        & (ui < camera.width)
        & (vi >= 0)
        & (vi < camera.height)
        & (expected_depth > 0)
    )
    color = np.zeros(expected_depth.shape + (3,), dtype=np.float32)
    sampled_depth = np.full(expected_depth.shape, np.inf)
    color[inside] = render.rgb[vi[inside], ui[inside]]
    sampled_depth[inside] = render.depth[vi[inside], ui[inside]]
    return color, sampled_depth, inside


def background_fallback_strategy(
    target: Camera,
    cameras: tuple[Camera, ...],
    renders: tuple[SceneRender, ...],
    warped: WarpedView,
    analysis: HoleAnalysis,
) -> StrategyResult:
    output = warped.rgb.copy()
    output_valid = warped.valid.copy()
    target_mask = analysis.hole_mask & ~output_valid
    world = target.unproject(analysis.estimated_background_depth)
    order = np.argsort([abs(cam.center[0] - target.center[0]) for cam in cameras])

    direct = np.zeros_like(target_mask)
    for index in order:
        camera = cameras[index]
        render = renders[index]
        color, sampled_depth, inside = _sample_source_rgb(world, camera, render)
        expected_depth = world[..., 2]
        tolerance = np.maximum(0.12, 0.025 * expected_depth)
        trustworthy = inside & (np.abs(sampled_depth - expected_depth) <= tolerance)
        take = target_mask & ~direct & trustworthy
        output[take] = color[take]
        output_valid[take] = True
        direct |= take

    remaining = target_mask & ~output_valid
    valid_depth = np.isfinite(warped.depth)
    far_level = (
        float(np.percentile(warped.depth[valid_depth], 85))
        if np.any(valid_depth)
        else np.inf
    )
    donors = warped.valid & (warped.depth > 0.68 * far_level)
    if np.any(remaining) and np.any(donors):
        nearest = distance_transform_edt(
            ~donors, return_distances=False, return_indices=True
        )
        rows, cols = nearest
        output[remaining] = warped.rgb[rows[remaining], cols[remaining]]
        output_valid[remaining] = True

    filled = target_mask & output_valid
    return StrategyResult(
        name="background_fallback",
        rgb=output,
        valid=output_valid,
        filled_mask=filled,
        metadata={
            "rule": "per-pixel source background sample, then nearest background-layer sample",
            "direct_source_fraction": float(direct.sum() / max(target_mask.sum(), 1)),
            "background_donor_fraction": float(
                (remaining & filled).sum() / max(target_mask.sum(), 1)
            ),
        },
    )


def reject_strategy(warped: WarpedView) -> StrategyResult:
    rejected = ~warped.valid
    output = warped.rgb.copy()
    output[rejected] = 0.0
    return StrategyResult(
        name="reject",
        rgb=output,
        valid=warped.valid.copy(),
        filled_mask=np.zeros(warped.valid.shape, dtype=bool),
        metadata={"rule": "emit no color where any source view lacks support"},
    )
