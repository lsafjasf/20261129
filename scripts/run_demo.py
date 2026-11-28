"""Run all head-motion scenarios and dump per-frame coverage/bandwidth logs."""

from __future__ import annotations

import math
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from tile_prefetch import trajectory
from tile_prefetch.planner import PrefetchConfig
from tile_prefetch.player import PlayerConfig, TilePlayer


SCENARIOS = {
    "stationary": trajectory.stationary(),
    "constant_pan": trajectory.constant_pan(),
    "fast_flick": trajectory.fast_flick(),
    "hard_stop": trajectory.pan_then_hard_stop(),
    "mixed": trajectory.mixed(),
}


def last_frame_baseline() -> TilePlayer:
    return TilePlayer(
        PlayerConfig(prediction_horizon_s=0.0),
        PrefetchConfig(base_radius=1, speed_radius_gain=0.0,
                       max_prefetch_radius=1),
    )


def main(output_dir: str = "artifacts/runs") -> None:
    os.makedirs(output_dir, exist_ok=True)
    header = (
        f"{'scenario':<14}{'HQ coverage':>12}{'base cov':>10}"
        f"{'mismatch':>10}{'extra bw':>10}{'black':>7}"
        f"{'blind HQ':>10}{'blind black':>12}")
    print(header)
    print("-" * len(header))
    for name, traj in SCENARIOS.items():
        metrics = TilePlayer().run(traj)
        baseline = last_frame_baseline().run(traj)
        metrics.write_jsonl(os.path.join(output_dir, f"{name}.jsonl"))
        summary = metrics.summary()
        blind_summary = baseline.summary()
        black_frames = sum(1 for frame in metrics.frames
                           if frame.coverage == 0.0)
        blind_black = sum(1 for frame in baseline.frames
                          if frame.coverage == 0.0)
        print(
            f"{name:<14}{summary['mean_coverage']:>12.3f}"
            f"{summary['mean_base_coverage']:>10.3f}"
            f"{summary['mismatch_rate']:>10.3f}"
            f"{summary['extra_bandwidth_ratio']:>10.3f}"
            f"{black_frames:>7}"
            f"{blind_summary['mean_coverage']:>10.3f}"
            f"{blind_black:>12}")
    print(f"\nper-frame logs written to {output_dir}/")


if __name__ == "__main__":
    main()
