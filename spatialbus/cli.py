from __future__ import annotations

import argparse
from pathlib import Path

from .degradation import BudgetRenderer, decide_under_budget
from .demo import default_probe_grid, two_listener_scene
from .report import build_report, format_budget_table, write_budget_csv, write_report


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="spatialbus",
        description="Compare per-listener HRTF/XTC render plans under a MAC budget.",
    )
    parser.add_argument(
        "--budgets",
        nargs="+",
        type=float,
        default=[6.0, 10.0, 16.0, 24.0, 32.0, 45.0, 60.0],
        metavar="MMAC_S",
        help="compute budgets in million real-MAC-equivalent operations per second",
    )
    parser.add_argument(
        "--output",
        default="artifacts/multilistener_report.json",
        help="JSON report path",
    )
    parser.add_argument(
        "--csv",
        default="artifacts/multilistener_budget.csv",
        help="CSV budget summary path",
    )
    parser.add_argument("--sample-rate", type=int, default=48_000)
    parser.add_argument("--fft-size", type=int, default=1024)
    parser.add_argument("--hop-size", type=int, default=512)
    parser.add_argument("--probe-count", type=int, default=48)
    parser.add_argument("--no-files", action="store_true", help="print only")
    return parser


def main(argv: list[str] | None = None) -> int:
    args = _parser().parse_args(argv)
    scene = two_listener_scene()
    indices, frequencies = default_probe_grid(args.sample_rate, args.fft_size, args.probe_count)
    renderer = BudgetRenderer(
        scene,
        sample_rate_hz=args.sample_rate,
        fft_size=args.fft_size,
        hop_size=args.hop_size,
        probe_indices=indices,
        probe_frequencies_hz=frequencies,
    )
    decisions = [decide_under_budget(renderer, budget) for budget in args.budgets]
    reference = renderer.reference()

    print(
        "Reference: ideal per-listener HRTF, "
        f"{reference.cost_mmac_s:.2f} MMAC/s, "
        f"SNR {reference.metrics.snr_db:.2f} dB, "
        f"leak {reference.metrics.leakage_db:.2f} dB"
    )
    print(format_budget_table(decisions))
    if not args.no_files:
        report = build_report(renderer, decisions)
        write_report(args.output, report)
        write_budget_csv(args.csv, decisions)
        print(f"Wrote {Path(args.output)}")
        print(f"Wrote {Path(args.csv)}")
    return 0
