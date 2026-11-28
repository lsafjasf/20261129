import json

import numpy as np
import pytest

from freeview_holes.masks import analyze_holes, ground_truth_holes
from freeview_holes.metrics import evaluate_strategy
from freeview_holes.pipeline import PipelineConfig, analyze_case, run_pipeline
from freeview_holes.scene import LayeredScene, make_cameras, make_target
from freeview_holes.strategies import (
    background_fallback_strategy,
    nearest_neighbor_strategy,
    reject_strategy,
)
from freeview_holes.warp import warp_to_target


@pytest.fixture(scope="module")
def rig():
    scene = LayeredScene()
    cameras = make_cameras()
    renders = tuple(scene.render(camera) for camera in cameras)
    return scene, cameras, renders


@pytest.fixture(scope="module")
def sample(rig):
    scene, cameras, renders = rig
    return analyze_case(
        make_target(cameras[1], 0.12),
        cameras,
        renders,
        scene,
        PipelineConfig(),
    )


def test_scene_has_ordered_surfaces(rig):
    scene, cameras, _ = rig
    render = scene.render(cameras[1])
    assert render.rgb.shape == (400, 640, 3)
    assert render.depth.shape == (400, 640)
    assert render.depth.max() == pytest.approx(scene.wall_depth)
    assert render.depth.min() < 2.5
    assert np.count_nonzero(render.object_id == 0) > 0.3 * render.depth.size


def test_anchor_view_warps_onto_itself(rig):
    _, cameras, renders = rig
    target = make_target(cameras[1], 0.0)
    warped = warp_to_target((cameras[1],), (renders[1],), target)
    assert warped.valid.mean() > 0.995
    analysis = analyze_holes(
        target, LayeredScene().render(target), warped, cameras, renders
    )
    assert analysis.hole_mask.sum() == 0


def test_mask_combines_evidence_and_partitions_holes(sample):
    analysis = sample.analysis
    assert analysis.hole_mask.sum() > 0
    assert np.all(analysis.hole_mask <= analysis.boundary_cue)
    assert np.any(analysis.anchor_visible_count[analysis.hole_mask] == 0)
    assert np.all(analysis.hole_mask == (analysis.recoverable_mask | analysis.unrecoverable_mask))
    assert not np.any(analysis.recoverable_mask & analysis.unrecoverable_mask)


def test_background_fallback_beats_nearest_neighbor(rig, sample):
    scene, cameras, renders = rig
    nearest = nearest_neighbor_strategy(sample.warped, sample.analysis)
    background = background_fallback_strategy(
        sample.target,
        cameras,
        renders,
        sample.warped,
        sample.analysis,
    )
    nearest_metrics = evaluate_strategy(nearest, sample.render.rgb, sample.gt_holes)
    background_metrics = evaluate_strategy(background, sample.render.rgb, sample.gt_holes)
    assert background_metrics["hole_coverage"] > 0.9
    assert background_metrics["hole_mae"] < nearest_metrics["hole_mae"] * 0.5
    assert background_metrics["hole_mae"] < 0.05
    hole_colors = np.round(background.rgb[sample.analysis.hole_mask] * 255).astype(int)
    assert np.unique(hole_colors, axis=0).shape[0] > 20


def test_reject_policy_does_not_fabricate_hole_color(sample):
    result = reject_strategy(sample.warped)
    holes = sample.analysis.hole_mask
    assert not np.any(result.valid[holes])
    assert np.all(result.rgb[holes] == 0.0)
    assert result.filled_mask.sum() == 0


def test_end_to_end_artifacts(tmp_path):
    config = PipelineConfig(
        novel_x=(0.12,),
        sample_x=0.12,
        output_dir=tmp_path,
    )
    result = run_pipeline(config)
    assert result["summary"]["mask_mean_iou"] is not None
    assert result["sweep"][0]["strategies"]["background_fallback"]
    metrics_path = tmp_path / "metrics.json"
    assert metrics_path.exists()
    loaded = json.loads(metrics_path.read_text())
    assert loaded["config"]["reject_threshold"] == pytest.approx(0.04)
    assert (tmp_path / "figures" / "strategies_overview.png").exists()
