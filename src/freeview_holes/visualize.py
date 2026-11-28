"""Matplotlib figures for diagnostics and strategy comparison."""

from __future__ import annotations

from pathlib import Path

import matplotlib

matplotlib.use("Agg")

import matplotlib.pyplot as plt
import numpy as np
from matplotlib.colors import ListedColormap

from .pipeline import TargetCase
from .scene import Camera, SceneRender


def _clean(ax) -> None:
    ax.axis("off")


def _dim(image: np.ndarray, factor: float = 0.3) -> np.ndarray:
    gray = image @ np.array([0.299, 0.587, 0.114])
    return np.repeat((gray * factor)[..., None], 3, axis=-1)


def render_scene_overview(
    cameras: tuple[Camera, ...],
    renders: tuple[SceneRender, ...],
    sample: TargetCase,
    path: Path,
) -> None:
    fig, axes = plt.subplots(2, 4, figsize=(15, 6.6), constrained_layout=True)
    for index, (camera, render) in enumerate(zip(cameras, renders, strict=True)):
        axes[0, index].imshow(render.rgb)
        axes[0, index].set_title(
            f"{camera.name}  x={camera.position[0]:+.2f}", fontsize=10
        )
        axes[1, index].imshow(render.depth, cmap="viridis")
        axes[1, index].set_title("depth (m)", fontsize=9)
        _clean(axes[0, index])
        _clean(axes[1, index])
    axes[0, 3].imshow(sample.render.rgb)
    axes[0, 3].set_title(f"target x={sample.target.position[0]:+.2f}", fontsize=10)
    axes[1, 3].imshow(sample.render.depth, cmap="viridis")
    axes[1, 3].set_title("target depth (m)", fontsize=9)
    _clean(axes[0, 3])
    _clean(axes[1, 3])
    fig.suptitle("Three-camera rig and held-out target render", fontsize=13)
    fig.savefig(path, dpi=170)
    plt.close(fig)


def _mask_overlay(case: TargetCase) -> np.ndarray:
    image = _dim(case.render.rgb, 0.25)
    image[case.analysis.boundary_cue] += np.array([0.0, 0.18, 0.22])
    image[case.analysis.hole_mask] = np.array([0.95, 0.16, 0.12])
    image[case.analysis.unrecoverable_mask] = np.array([1.0, 0.55, 0.05])
    image[case.analysis.out_of_field] = np.array([0.12, 0.28, 0.95])
    return np.clip(image, 0.0, 1.0)


def _candidate_overlay(case: TargetCase) -> np.ndarray:
    image = _dim(case.render.rgb, 0.25)
    image[case.analysis.boundary_cue] += np.array([0.0, 0.22, 0.25])
    image[case.analysis.far_side_cue] += np.array([0.30, 0.22, 0.0])
    return np.clip(image, 0.0, 1.0)


def _error_map(image: np.ndarray, reference: np.ndarray, mask: np.ndarray) -> np.ndarray:
    error = np.abs(image - reference).mean(axis=-1)
    return np.where(mask, error, np.nan)


def render_strategy_overview(case: TargetCase, path: Path) -> None:
    strategies = case.strategies
    gt = case.render.rgb
    raw = case.warped.rgb.copy()
    raw[~case.warped.valid] = 0.02
    figure, axes = plt.subplots(4, 3, figsize=(14, 15), constrained_layout=True)

    panels = [
        (gt, "Ground truth", None),
        (raw, "Raw anchor warp (holes black)", None),
        (case.warped.depth, "Forward-warp z-buffer", "viridis"),
        (case.analysis.depth_cue, "Depth discontinuity cue", "gray"),
        (case.analysis.visible_count, "Visibility: source count", "viridis"),
        (_candidate_overlay(case), "Foreground boundary + far side", None),
        (_mask_overlay(case), "Combined disocclusion mask", None),
        (strategies["nearest_neighbor"].rgb, "A: nearest-neighbor fill", None),
        (strategies["background_fallback"].rgb, "B: background fallback", None),
        (strategies["reject"].rgb, "C: reject (no invented color)", None),
        (
            _error_map(
                strategies["nearest_neighbor"].rgb,
                gt,
                case.analysis.hole_mask,
            ),
            "Nearest-neighbor error",
            "magma",
        ),
        (
            _error_map(
                strategies["background_fallback"].rgb,
                gt,
                case.analysis.hole_mask,
            ),
            "Background-fallback error",
            "magma",
        ),
    ]
    for ax, (image, title, cmap) in zip(axes.ravel(), panels, strict=True):
        if cmap == "viridis" and image.ndim == 2 and title.startswith("Visibility"):
            ax.imshow(image, cmap=ListedColormap(["#111111", "#2d6c8a", "#67b879", "#f0d35b"]), vmin=0, vmax=3)
        else:
            ax.imshow(image, cmap=cmap)
        ax.set_title(title, fontsize=10)
        _clean(ax)
    for ax in axes[3, 1:]:
        ax.images[0].set_clim(0.0, 0.42)
    figure.suptitle(
        f"Target x={case.target.position[0]:+.2f} | "
        f"predicted holes {100 * case.analysis.hole_ratio:.2f}% | "
        f"GT holes {100 * case.gt_holes.mean():.2f}%",
        fontsize=13,
    )
    figure.savefig(path, dpi=170)
    plt.close(figure)


def _plot_optional(ax, x, values, **kwargs) -> None:
    clean = np.asarray(
        [np.nan if value is None else value for value in values], dtype=float
    )
    ax.plot(x, clean, **kwargs)


def render_sweep(result: dict, path: Path) -> None:
    rows = result["sweep"]
    x = np.array([row["novel_x"] for row in rows])
    threshold = result["config"]["reject_threshold"]
    style = {
        "nearest_neighbor": ("#2b6cb0", "o", "nearest neighbor"),
        "background_fallback": ("#d97706", "s", "background fallback"),
        "reject": ("#4b5563", "^", "reject"),
    }
    fig, axes = plt.subplots(2, 2, figsize=(13, 8.2), constrained_layout=True)

    ax = axes[0, 0]
    ax.plot(x, [100 * row["hole_ratio"] for row in rows], "-o", color="#c53030", label="masked holes")
    ax.plot(x, [100 * row["gt_hole_ratio"] for row in rows], "--", color="#2b6cb0", label="ground-truth holes")
    ax.plot(x, [100 * row["uncovered_ratio"] for row in rows], ":", color="#718096", label="all uncovered")
    ax.axhline(100 * threshold, color="#805ad5", ls="--", lw=1.2, label="reject threshold")
    ax.set(title="Hole load vs viewpoint offset", xlabel="novel camera x", ylabel="pixel ratio (%)")
    ax.grid(alpha=0.2)
    ax.legend(fontsize=8)

    ax = axes[0, 1]
    ax.plot(x, [row["mask"]["precision"] for row in rows], "-o", color="#2f855a", label="precision")
    ax.plot(x, [row["mask"]["recall"] for row in rows], "-s", color="#b7791f", label="recall")
    ax.plot(x, [row["mask"]["iou"] for row in rows], "-^", color="#2b6cb0", label="IoU")
    ax.set(title="Disocclusion-mask quality", xlabel="novel camera x", ylabel="score", ylim=(0, 1.05))
    ax.grid(alpha=0.2)
    ax.legend(fontsize=8)

    ax = axes[1, 0]
    for name in ("nearest_neighbor", "background_fallback"):
        color, marker, label = style[name]
        values = [
            row["strategies"][name]["quality_on_gt_holes"]["hole_mae"] for row in rows
        ]
        _plot_optional(ax, x, values, marker=marker, color=color, label=label)
    ax.set(title="Hole-region MAE (evaluated on GT holes)", xlabel="novel camera x", ylabel="MAE")
    ax.grid(alpha=0.2)
    ax.legend(fontsize=8)

    ax = axes[1, 1]
    for name in ("nearest_neighbor", "background_fallback"):
        color, marker, label = style[name]
        coverage = [
            row["strategies"][name]["quality_on_gt_holes"]["frame_coverage"] for row in rows
        ]
        _plot_optional(ax, x, coverage, marker=marker, color=color, label=label)
    reject_coverage = [
        row["strategies"]["reject"]["quality_on_gt_holes"]["frame_coverage"] for row in rows
    ]
    _plot_optional(ax, x, reject_coverage, marker="^", color=style["reject"][0], label="reject valid pixels")
    accepted = [not row["frame_decision"]["rejected"] for row in rows]
    ax.scatter(x, [1.03 if value else 0.97 for value in accepted], marker="|", s=160, color="#805ad5", label="reject decision")
    ax.set(title="Output coverage", xlabel="novel camera x", ylabel="valid pixel ratio", ylim=(0.9, 1.04))
    ax.grid(alpha=0.2)
    ax.legend(fontsize=8, loc="lower right")

    fig.suptitle("Depth/visibility/foreground mask and policy sweep", fontsize=13)
    fig.savefig(path, dpi=170)
    plt.close(fig)
