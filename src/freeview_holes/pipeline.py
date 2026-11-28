"""End-to-end experiment for the three-camera free-viewpoint demo."""

from __future__ import annotations

import json
import math
from dataclasses import dataclass, field
from pathlib import Path

import numpy as np

from .masks import HoleAnalysis, analyze_holes, ground_truth_holes, mask_quality
from .metrics import evaluate_strategy
from .scene import Camera, LayeredScene, SceneRender, make_cameras, make_target
from .strategies import (
    StrategyResult,
    background_fallback_strategy,
    nearest_neighbor_strategy,
    reject_strategy,
)
from .warp import WarpedView, warp_to_target


@dataclass(frozen=True)
class PipelineConfig:
    novel_x: tuple[float, ...] = tuple(np.round(np.arange(-0.24, 0.241, 0.06), 2))
    sample_x: float = 0.12
    anchor_index: int = 1
    splat_radius: int = 1
    reject_threshold: float = 0.04
    output_dir: Path = Path("artifacts")


@dataclass
class TargetCase:
    target: Camera
    render: SceneRender
    warped: WarpedView
    analysis: HoleAnalysis
    gt_holes: np.ndarray
    strategies: dict[str, StrategyResult] = field(default_factory=dict)


def _finite_values(values: list[float | None]) -> list[float]:
    return [
        float(value)
        for value in values
        if value is not None and math.isfinite(float(value))
    ]


def _mean_or_none(values: list[float | None]) -> float | None:
    finite = _finite_values(values)
    return float(np.mean(finite)) if finite else None


def _json_safe(value):
    if isinstance(value, dict):
        return {str(key): _json_safe(item) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [_json_safe(item) for item in value]
    if isinstance(value, (np.integer,)):
        return int(value)
    if isinstance(value, (np.floating, float)):
        number = float(value)
        return number if math.isfinite(number) else None
    if isinstance(value, np.bool_):
        return bool(value)
    return value


def analyze_case(
    target: Camera,
    cameras: tuple[Camera, ...],
    renders: tuple[SceneRender, ...],
    scene: LayeredScene,
    config: PipelineConfig,
) -> TargetCase:
    target_render = scene.render(target)
    warped = warp_to_target(
        (cameras[config.anchor_index],),
        (renders[config.anchor_index],),
        target,
        splat_radius=config.splat_radius,
    )
    analysis = analyze_holes(
        target,
        target_render,
        warped,
        cameras,
        renders,
        anchor_index=config.anchor_index,
    )
    gt_holes = ground_truth_holes(
        target, target_render, cameras, renders, anchor_index=config.anchor_index
    )
    return TargetCase(
        target=target,
        render=target_render,
        warped=warped,
        analysis=analysis,
        gt_holes=gt_holes,
        strategies={
            "nearest_neighbor": nearest_neighbor_strategy(warped, analysis),
            "background_fallback": background_fallback_strategy(
                target, cameras, renders, warped, analysis
            ),
            "reject": reject_strategy(warped),
        },
    )


def _strategy_row(case: TargetCase, config: PipelineConfig) -> dict:
    mask_stats = mask_quality(case.analysis.hole_mask, case.gt_holes)
    rejected = case.analysis.hole_ratio > config.reject_threshold
    strategies = {}
    for name, result in case.strategies.items():
        metrics_on_gt = evaluate_strategy(result, case.render.rgb, case.gt_holes)
        metrics_on_mask = evaluate_strategy(result, case.render.rgb, case.analysis.hole_mask)
        strategies[name] = {
            "metadata": result.metadata,
            "quality_on_gt_holes": metrics_on_gt,
            "quality_on_predicted_holes": metrics_on_mask,
            "frame_accepted": not rejected if name == "reject" else True,
        }
    return {
        "novel_x": float(case.target.position[0]),
        "hole_ratio": case.analysis.hole_ratio,
        "gt_hole_ratio": float(case.gt_holes.mean()),
        "uncovered_ratio": float((~case.warped.valid).mean()),
        "unresolved_ratio": float(case.analysis.unresolved_mask.mean()),
        "out_of_field_ratio": float(case.analysis.out_of_field.mean()),
        "recoverable_ratio": float(case.analysis.recoverable_mask.mean()),
        "unrecoverable_ratio": float(case.analysis.unrecoverable_mask.mean()),
        "mask": mask_stats,
        "frame_decision": {
            "reject_threshold": config.reject_threshold,
            "rejected": rejected,
        },
        "strategies": strategies,
    }


def _summary(rows: list[dict]) -> dict:
    names = ("nearest_neighbor", "background_fallback", "reject")
    strategies = {}
    for name in names:
        gt_metrics = [row["strategies"][name]["quality_on_gt_holes"] for row in rows]
        strategies[name] = {
            "mean_hole_mae": _mean_or_none([item["hole_mae"] for item in gt_metrics]),
            "mean_hole_psnr": _mean_or_none([item["hole_psnr"] for item in gt_metrics]),
            "mean_hole_ssim": _mean_or_none([item["hole_ssim"] for item in gt_metrics]),
            "mean_hole_coverage": _mean_or_none(
                [item["hole_coverage"] for item in gt_metrics]
            ),
            "mean_frame_coverage": _mean_or_none(
                [item["frame_coverage"] for item in gt_metrics]
            ),
            "mean_seam_error": _mean_or_none([item["seam_error"] for item in gt_metrics]),
        }
    strategies["reject"].update(
        {
            "mean_hole_mae": None,
            "mean_hole_psnr": None,
            "mean_hole_ssim": None,
            "mean_hole_coverage": 0.0,
            "mean_seam_error": None,
        }
    )
    accepted = [not row["frame_decision"]["rejected"] for row in rows]
    strategies["reject"]["frame_accept_rate"] = float(np.mean(accepted))
    return {
        "mask_mean_iou": _mean_or_none([row["mask"]["iou"] for row in rows]),
        "mask_mean_precision": _mean_or_none(
            [row["mask"]["precision"] for row in rows]
        ),
        "mask_mean_recall": _mean_or_none([row["mask"]["recall"] for row in rows]),
        "strategies": strategies,
    }


def run_pipeline(config: PipelineConfig | None = None) -> dict:
    config = config or PipelineConfig()
    scene = LayeredScene()
    cameras = make_cameras()
    renders = tuple(scene.render(camera) for camera in cameras)
    cases = {
        round(x, 2): analyze_case(
            make_target(cameras[config.anchor_index], x),
            cameras,
            renders,
            scene,
            config,
        )
        for x in config.novel_x
    }
    rows = [_strategy_row(case, config) for case in cases.values()]
    result = {
        "scene": {
            "name": "layered_synthetic",
            "source_size": [cameras[0].width, cameras[0].height],
            "target_size": [
                cases[round(config.sample_x, 2)].target.width,
                cases[round(config.sample_x, 2)].target.height,
            ],
            "anchor_camera": cameras[config.anchor_index].name,
            "background_depth": scene.wall_depth,
        },
        "cameras": [
            {"name": camera.name, "position": list(camera.position)}
            for camera in cameras
        ],
        "config": {
            "novel_x": list(config.novel_x),
            "sample_x": config.sample_x,
            "splat_radius": config.splat_radius,
            "reject_threshold": config.reject_threshold,
        },
        "sweep": rows,
        "summary": _summary(rows),
    }
    output_dir = Path(config.output_dir)
    output_dir.mkdir(parents=True, exist_ok=True)
    (output_dir / "metrics.json").write_text(
        json.dumps(_json_safe(result), indent=2), encoding="utf-8"
    )

    from .visualize import render_scene_overview, render_strategy_overview, render_sweep

    figures = output_dir / "figures"
    figures.mkdir(parents=True, exist_ok=True)
    sample = cases[round(config.sample_x, 2)]
    render_scene_overview(cameras, renders, sample, figures / "scene_overview.png")
    render_strategy_overview(sample, figures / "strategies_overview.png")
    render_sweep(result, figures / "sweep_curves.png")
    return result
