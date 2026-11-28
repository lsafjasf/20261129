"""Forward warping with depth buffering and per-view visibility."""

from __future__ import annotations

from dataclasses import dataclass

import numpy as np
from scipy.ndimage import binary_dilation, maximum_filter, minimum_filter

from .scene import Camera, SceneRender


@dataclass
class WarpedView:
    rgb: np.ndarray
    depth: np.ndarray
    object_id: np.ndarray
    valid: np.ndarray
    support_count: np.ndarray
    winner_count: np.ndarray
    source_depth: np.ndarray
    source_object_id: np.ndarray
    source_edge: np.ndarray
    source_far_side: np.ndarray


def depth_edge(depth: np.ndarray, threshold: float = 0.22) -> np.ndarray:
    """Mark silhouettes using a local depth jump, not absolute depth."""
    dx = np.zeros_like(depth, dtype=bool)
    dy = np.zeros_like(depth, dtype=bool)
    dx[:, 1:] = np.abs(depth[:, 1:] - depth[:, :-1]) > threshold
    dy[1:, :] = np.abs(depth[1:, :] - depth[:-1, :]) > threshold
    return binary_dilation(dx | dy, iterations=1)


def far_side_cue(
    depth: np.ndarray, edge: np.ndarray, threshold: float = 0.22, reach: int = 11
) -> np.ndarray:
    """Mark the far/background side of a depth discontinuity."""
    radius = 2 * reach + 1
    local_min = minimum_filter(depth, size=radius, mode="nearest")
    local_max = maximum_filter(depth, size=radius, mode="nearest")
    near_edge = binary_dilation(edge, iterations=2)
    far = (depth > local_min + threshold) & (local_max > depth + threshold)
    return far & near_edge


def _scatter_camera(
    camera: Camera,
    render: SceneRender,
    target: Camera,
    splat_radius: int,
) -> tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray, np.ndarray]:
    height, width = target.height, target.width
    edge = depth_edge(render.depth)
    far = far_side_cue(render.depth, edge)
    points = camera.unproject(render.depth.astype(np.float64))
    u, v, z = target.project(points)
    ti = np.rint(u).astype(np.int64)
    vi = np.rint(v).astype(np.int64)
    keep = (z > 1e-6) & (ti >= 0) & (ti < width) & (vi >= 0) & (vi < height)

    offsets = np.arange(-splat_radius, splat_radius + 1)
    off_y, off_x = np.meshgrid(offsets, offsets, indexing="ij")
    off_x = off_x.ravel()
    off_y = off_y.ravel()

    src_i = np.nonzero(keep)[0]
    src_j = np.nonzero(keep)[1]
    flat_depth = np.repeat(z[keep], off_x.size)
    flat_color = np.repeat(render.rgb[src_i, src_j], off_x.size, axis=0)
    flat_obj = np.repeat(render.object_id[src_i, src_j], off_x.size)
    flat_edge = np.repeat(edge[src_i, src_j], off_x.size)
    flat_far = np.repeat(far[src_i, src_j], off_x.size)
    flat_idx = np.repeat(vi[keep] * width + ti[keep], off_x.size)
    flat_idx += np.tile(off_y * width + off_x, keep.sum())

    in_bounds = (flat_idx >= 0) & (flat_idx < height * width)
    flat_idx = flat_idx[in_bounds]
    flat_depth = flat_depth[in_bounds]
    flat_color = flat_color[in_bounds]
    flat_obj = flat_obj[in_bounds]
    flat_edge = flat_edge[in_bounds]
    flat_far = flat_far[in_bounds]

    order = np.lexsort((flat_depth, flat_idx))
    sorted_idx = flat_idx[order]
    sorted_depth = flat_depth[order]
    unique_idx, first = np.unique(sorted_idx, return_index=True)
    output_depth = np.full(height * width, np.inf, dtype=np.float32)
    output_color = np.zeros((height * width, 3), dtype=np.float32)
    output_obj = np.full(height * width, -1, dtype=np.int8)
    output_edge = np.zeros(height * width, dtype=bool)
    output_far = np.zeros(height * width, dtype=bool)
    output_depth[unique_idx] = sorted_depth[first]
    output_color[unique_idx] = flat_color[order][first]
    output_obj[unique_idx] = flat_obj[order][first]
    output_edge[unique_idx] = flat_edge[order][first]
    output_far[unique_idx] = flat_far[order][first]
    return (
        output_depth.reshape(height, width),
        output_color.reshape(height, width, 3),
        output_obj.reshape(height, width),
        output_edge.reshape(height, width),
        output_far.reshape(height, width),
    )


def warp_to_target(
    cameras: tuple[Camera, ...],
    renders: tuple[SceneRender, ...],
    target: Camera,
    splat_radius: int = 1,
) -> WarpedView:
    per_depth = []
    per_color = []
    per_obj = []
    per_edge = []
    per_far = []
    for camera, render in zip(cameras, renders, strict=True):
        depth, color, obj, edge, far = _scatter_camera(
            camera, render, target, splat_radius
        )
        per_depth.append(depth)
        per_color.append(color)
        per_obj.append(obj)
        per_edge.append(edge)
        per_far.append(far)

    stack_depth = np.stack(per_depth)
    stack_color = np.stack(per_color)
    valid = np.isfinite(stack_depth)
    winner = np.argmin(stack_depth, axis=0)
    winner_depth = np.take_along_axis(stack_depth, winner[None], axis=0)[0]
    winner_color = np.take_along_axis(
        stack_color, winner[None, :, :, None], axis=0
    )[0]
    winner_obj = np.take_along_axis(
        np.stack(per_obj), winner[None, :, :], axis=0
    )[0]
    support_count = valid.sum(axis=0).astype(np.int16)
    winner_count = (
        valid & np.isclose(stack_depth, winner_depth[None], rtol=1e-4, atol=1e-3)
    ).sum(axis=0).astype(np.int16)

    warped_edge = np.any(np.stack(per_edge), axis=0)
    warped_far = np.any(np.stack(per_far), axis=0)

    return WarpedView(
        rgb=winner_color.astype(np.float32),
        depth=winner_depth.astype(np.float32),
        object_id=winner_obj.astype(np.int8),
        valid=valid.any(axis=0),
        support_count=support_count,
        winner_count=winner_count,
        source_depth=stack_depth,
        source_object_id=np.stack(per_obj),
        source_edge=warped_edge,
        source_far_side=warped_far,
    )
