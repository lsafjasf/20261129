"""Command-line entry point."""

from __future__ import annotations

import argparse
from pathlib import Path

from .pipeline import PipelineConfig, run_pipeline


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Build disocclusion masks and compare three hole policies."
    )
    parser.add_argument("--output-dir", type=Path, default=Path("artifacts"))
    parser.add_argument("--reject-threshold", type=float, default=0.04)
    parser.add_argument("--sample-x", type=float, default=0.12)
    args = parser.parse_args()

    config = PipelineConfig(
        output_dir=args.output_dir,
        reject_threshold=args.reject_threshold,
        sample_x=args.sample_x,
    )
    result = run_pipeline(config)
    summary = result["summary"]
    print(f"mask IoU: {summary['mask_mean_iou']:.3f}")
    for name in ("nearest_neighbor", "background_fallback", "reject"):
        metrics = summary["strategies"][name]
        mae = metrics["mean_hole_mae"]
        label = "n/a" if mae is None else f"{mae:.4f}"
        print(
            f"{name}: hole MAE={label}, "
            f"coverage={metrics['mean_frame_coverage']:.3f}"
        )
    print(f"artifacts written to {args.output_dir.resolve()}")


if __name__ == "__main__":
    main()
