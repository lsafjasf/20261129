"""Build disocclusion masks from depth, visibility, and silhouette cues."""

from __future__ import annotations

from dataclasses import dataclass

import numpy as np
from scipy.ndimage import binary_dilation, distance_transform_edt, maximum_filter

from .scene import Camera, SceneRender
from .warp import WarpedView, depth_edge, far_side_cue


@dataclass
class HoleAnalysis:
    hole_mask: np.ndarray
    recoverable_mask: np.ndarray
    unrecoverable_mask: np.ndarray
    unresolved_mask: np.ndarray
    out_of_field: np.ndarray
    depth_cue: np.ndarray
    boundary_cue: np.ndarray
    far_side_cue: np.ndarray
    visible_count: np.ndarray
    anchor_visible_count: np.ndarray
    occluded_count: np.ndarray
    in_fov_count: np.ndarray
    estimated_background_depth: np.ndarray

    @property
    def hole_ratio(self) -> float:
        return float(self.hole_mask.mean())


def fill_invalid_depth(depth: np.ndarray) -> np.ndarray:
    valid = np.isfinite(depth) & (depth > 0)
    if not np.any(valid):
        return np.full_like(depth, 1.0)
    nearest = distance_transform_edt(~valid, return_distances=False, return_indices=True)
    return depth[tuple(nearest)]


def _sample_source_depth(
    world_points: np.ndarray, camera: Camera, render: SceneRender
) -> tuple[np.ndarray, np.ndarray]:
    u, v, expected_depth = camera.project(world_points)
    ui = np.rint(u).astype(np.int64)
    vi = np.rint(v).astype(np.int64)
    in_bounds = (
        (ui >= 0)
        & (ui < camera.width)
        & (vi >= 0)
        & (vi < camera.height)
        & (expected_depth > 0)
    )
    sampled = np.full(expected_depth.shape, np.inf, dtype=np.float64)
    sampled[in_bounds] = render.depth[vi[in_bounds], ui[in_bounds]]
    return sampled, in_bounds


def _visibility_counts(
    target: Camera,
    depth: np.ndarray,
    cameras: tuple[Camera, ...],
    renders: tuple[SceneRender, ...],
) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
    world = target.unproject(depth)
    visible = np.zeros(depth.shape, dtype=np.int16)
    occluded = np.zeros_like(visible)
    in_fov = np.zeros_like(visible)
    for camera, render in zip(cameras, renders, strict=True):
        sampled, inside = _sample_source_depth(world, camera, render)
        tolerance = np.maximum(0.09, 0.018 * depth)
        visible += inside & (np.abs(sampled - depth) <= tolerance)
        occluded += (
            inside
            & np.isfinite(sampled)
            & (sampled < depth - tolerance)
        )
        in_fov += inside
    return visible.astype(np.int16), occluded.astype(np.int16), in_fov.astype(np.int16)


def analyze_holes(
    target: Camera,
    target_render: SceneRender,
    warped: WarpedView,
    cameras: tuple[Camera, ...],
    renders: tuple[SceneRender, ...],
    anchor_index: int = 1,
) -> HoleAnalysis:
    valid_depth = np.isfinite(warped.depth)
    background_level = (
        float(np.percentile(warped.depth[valid_depth], 85))
        if np.any(valid_depth)
        else 1.0
    )
    filled_depth = fill_invalid_depth(warped.depth)
    local_background = maximum_filter(filled_depth, size=31, mode="nearest")
    background_depth = np.maximum(local_background, background_level)
    visible_count, occluded_count, in_fov_count = _visibility_counts(
        target, background_depth, cameras, renders
    )
    anchor_visible, anchor_occluded, _ = _visibility_counts(
        target, background_depth, (cameras[anchor_index],), (renders[anchor_index],)
    )

    target_edge = depth_edge(filled_depth)
    target_far = far_side_cue(filled_depth, target_edge)
    depth_cue = target_edge | warped.source_edge
    far_cue = target_far | warped.source_far_side
    boundary_cue = binary_dilation(depth_cue, iterations=10)
    far_side = binary_dilation(far_cue, iterations=5)

    uncovered = ~warped.valid
    out_of_field = uncovered & (in_fov_count == 0)
    visibility_evidence = anchor_occluded > 0
    hole_mask = (
        uncovered
        & boundary_cue
        & visibility_evidence
        & ~out_of_field
    )
    recoverable_mask = hole_mask & (visible_count > 0)
    unrecoverable_mask = hole_mask & (visible_count == 0)
    unresolved_mask = uncovered & ~hole_mask

    return HoleAnalysis(
        hole_mask=hole_mask,
        recoverable_mask=recoverable_mask,
        unrecoverable_mask=unrecoverable_mask,
        unresolved_mask=unresolved_mask,
        out_of_field=out_of_field,
        depth_cue=depth_cue,
        boundary_cue=boundary_cue,
        far_side_cue=far_side,
        visible_count=visible_count,
        anchor_visible_count=anchor_visible,
        occluded_count=occluded_count,
        in_fov_count=in_fov_count,
        estimated_background_depth=background_depth,
    )


def ground_truth_holes(
    target: Camera,
    target_render: SceneRender,
    cameras: tuple[Camera, ...],
    renders: tuple[SceneRender, ...],
    anchor_index: int = 1,
) -> np.ndarray:
    """Background pixels hidden from the anchor camera but present at the target."""
    visible, _, in_fov = _visibility_counts(
        target,
        target_render.depth.astype(np.float64),
        (cameras[anchor_index],),
        (renders[anchor_index],),
    )
    background = target_render.object_id == 0
    return background & (visible == 0) & (in_fov > 0)


def mask_quality(predicted: np.ndarray, truth: np.ndarray) -> dict[str, float]:
    tp = int(np.count_nonzero(predicted & truth))
    fp = int(np.count_nonzero(predicted & ~truth))
    fn = int(np.count_nonzero(~predicted & truth))
    union = tp + fp + fn
    precision = tp / (tp + fp) if tp + fp else 1.0
    recall = tp / (tp + fn) if tp + fn else 1.0
    iou = tp / union if union else 1.0
    return {
        "precision": float(precision),
        "recall": float(recall),
        "iou": float(iou),
        "true_positive": float(tp),
        "false_positive": float(fp),
        "false_negative": float(fn),
    }
