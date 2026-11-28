from __future__ import annotations

import csv
import math
from pathlib import Path
from typing import Sequence

from .degradation import BudgetDecision, BudgetRenderer, PlanEvaluation
from .evaluation import PlanMetrics
from .geometry import Scene
from .model import ComplexMatrix


def complex_record(value: complex) -> dict[str, float]:
    magnitude = abs(value)
    magnitude_db = -300.0 if magnitude <= 1e-15 else 20.0 * math.log10(magnitude)
    return {
        "real": round(value.real, 9),
        "imag": round(value.imag, 9),
        "magnitude_db": round(magnitude_db, 6),
        "phase_deg": round(math.degrees(math.atan2(value.imag, value.real)), 6),
    }


def matrix_record(matrix: ComplexMatrix) -> list[dict[str, float]]:
    return [complex_record(value) for row in matrix for value in row]


def metrics_record(metrics: PlanMetrics) -> dict[str, float | str]:
    return {
        "snr_db": round(metrics.snr_db, 6),
        "target_error_db": round(metrics.target_error_db, 6),
        "leakage_db": round(metrics.leakage_db, 6),
        "worst_listener_leakage_db": round(metrics.worst_listener_leakage_db, 6),
        "matrix_spill_db": round(metrics.matrix_spill_db, 6),
        "matrix_spill_path": metrics.matrix_spill_path,
        "desired_energy_db": round(metrics.desired_energy_db, 6),
        "error_energy_db": round(metrics.error_energy_db, 6),
        "leakage_energy_db": round(metrics.leakage_energy_db, 6),
    }


def plan_record(plan: PlanEvaluation) -> dict[str, object]:
    return {
        "config": {
            "taps": plan.config.taps,
            "active_objects": plan.config.active_objects,
            "group_mode": plan.config.group_mode,
            "group_count": plan.group_count,
        },
        "cost_mmac_s": round(plan.cost_mmac_s, 6),
        "active_source_ids": list(plan.active_source_ids),
        "metrics": metrics_record(plan.metrics),
    }


def budget_record(decision: BudgetDecision) -> dict[str, object]:
    utilization = (
        decision.selected.cost_mmac_s / decision.budget_mmac_s * 100.0
        if decision.budget_mmac_s > 0
        else math.inf
    )
    return {
        "budget_mmac_s": round(decision.budget_mmac_s, 6),
        "within_budget": decision.within_budget,
        "budget_utilization_pct": round(utilization, 6) if math.isfinite(utilization) else None,
        "feasible_candidates": decision.feasible_candidates,
        "selected": plan_record(decision.selected),
    }


def _nearest_probe(target_hz: float, frequencies_hz: Sequence[float]) -> tuple[int, float]:
    index = min(range(len(frequencies_hz)), key=lambda item: abs(frequencies_hz[item] - target_hz))
    return index, frequencies_hz[index]


def _matrix_entry_matrix(matrix: ComplexMatrix) -> list[list[dict[str, float]]]:
    return [[complex_record(value) for value in row] for row in matrix]


def _path_snapshot(renderer: BudgetRenderer, frequency_index: int) -> dict[str, object] | None:
    acoustic = renderer.acoustic
    matrix = acoustic.crosstalk_matrix(renderer.probe_frequencies_hz[frequency_index])
    ears = acoustic.ears()
    speakers = acoustic.speakers()
    best: dict[str, object] | None = None
    best_ratio = 0.0
    for ear_index, ear in enumerate(ears):
        direct_speaker_index = next(
            index
            for index, speaker in enumerate(speakers)
            if speaker.listener_id == ear.listener_id and speaker.side == ear.side
        )
        direct = abs(matrix[ear_index][direct_speaker_index])
        for speaker_index, speaker in enumerate(speakers):
            if speaker.listener_id == ear.listener_id:
                continue
            ratio = abs(matrix[ear_index][speaker_index]) / max(direct, 1e-15)
            if ratio > best_ratio:
                best_ratio = ratio
                best = {
                    "source_speaker": speaker.id,
                    "receiver_ear": ear.id,
                    "relative_to_direct_db": round(20.0 * math.log10(max(ratio, 1e-15)), 6),
                    "entry": complex_record(matrix[ear_index][speaker_index]),
                }
    return best


def probe_snapshot(renderer: BudgetRenderer, target_hz: float) -> dict[str, object]:
    frequency_index, actual_hz = _nearest_probe(target_hz, renderer.probe_frequencies_hz)
    reference = renderer.reference()
    transfer = reference.transfers[frequency_index]
    acoustic = renderer.acoustic
    ears = acoustic.ears()
    speakers = acoustic.speakers()
    hrtfs = []
    for listener in renderer.scene.listeners:
        sources = []
        for source in renderer.scene.sources:
            azimuth, elevation = renderer.hrtf.azimuth_elevation_deg(listener, source)
            sources.append(
                {
                    "source": source.id,
                    "azimuth_deg": round(azimuth, 6),
                    "elevation_deg": round(elevation, 6),
                    "ears": {
                        "L": complex_record(renderer.hrtf.ear_response(listener, source, "L", actual_hz)),
                        "R": complex_record(renderer.hrtf.ear_response(listener, source, "R", actual_hz)),
                    },
                }
            )
        hrtfs.append({"listener": listener.id, "sources": sources})
    speaker_matrices = [
        {
            "listener": listener.id,
            "rows": ["L", "R"],
            "columns": ["L", "R"],
            "values": _matrix_entry_matrix(acoustic.speaker_matrix(index, actual_hz)),
        }
        for index, listener in enumerate(renderer.scene.listeners)
    ]
    return {
        "target_hz": target_hz,
        "actual_hz": round(actual_hz, 6),
        "hrtf": hrtfs,
        "speaker_matrix": speaker_matrices,
        "crosstalk_matrix": {
            "rows": [ear.id for ear in ears],
            "columns": [speaker.id for speaker in speakers],
            "values": _matrix_entry_matrix(acoustic.crosstalk_matrix(actual_hz)),
        },
        "bus_reference": {
            "rows": [ear.id for ear in ears],
            "columns": [source.id for source in renderer.scene.sources],
            "desired": _matrix_entry_matrix(transfer.desired),
            "rendered": _matrix_entry_matrix(transfer.rendered),
            "local": _matrix_entry_matrix(transfer.local),
            "leak": _matrix_entry_matrix(transfer.leak),
        },
        "highest_cross_listener_path": _path_snapshot(renderer, frequency_index),
    }


def scene_record(scene: Scene) -> dict[str, object]:
    return {
        "listeners": [
            {
                "id": listener.id,
                "position_m": [listener.position.x, listener.position.y, listener.position.z],
                "yaw_deg": listener.yaw_deg,
                "ear_spacing_m": listener.ear_spacing_m,
            }
            for listener in scene.listeners
        ],
        "sources": [
            {
                "id": source.id,
                "position_m": [source.position.x, source.position.y, source.position.z],
                "priority": source.priority,
                "level": source.level,
            }
            for source in scene.sources
        ],
        "speaker_offset_m": scene.speaker_offset_m,
        "speaker_forward_m": scene.speaker_forward_m,
    }


def build_report(
    renderer: BudgetRenderer,
    decisions: Sequence[BudgetDecision],
    probe_targets_hz: Sequence[float] = (250.0, 1000.0, 4000.0, 8000.0),
) -> dict[str, object]:
    return {
        "schema": "spatialbus.multilistener.v1",
        "scene": scene_record(renderer.scene),
        "protocol": {
            "sample_rate_hz": renderer.sample_rate_hz,
            "fft_size": renderer.fft_size,
            "hop_size": renderer.hop_size,
            "probe_count": len(renderer.probe_frequencies_hz),
            "probe_range_hz": [
                round(renderer.probe_frequencies_hz[0], 6),
                round(renderer.probe_frequencies_hz[-1], 6),
            ],
            "reference": "ideal per-listener HRTF + per-listener 2x2 XTC + global 4x4 room crosstalk",
            "quality_denominator": "same ideal 4xN target at every probe for every plan",
            "selection_rule": "maximize target fidelity, then SNR, then minimize cost",
            "cost_unit": "million real-MAC-equivalent operations per second, excluding FFT overhead",
        },
        "full_reference": plan_record(renderer.reference()),
        "budget_comparison": [budget_record(decision) for decision in decisions],
        "matrix_snapshots": [probe_snapshot(renderer, target) for target in probe_targets_hz],
    }


def write_report(path: str | Path, report: dict[str, object]) -> None:
    import json

    destination = Path(path)
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_text(json.dumps(report, indent=2, sort_keys=False) + "\n", encoding="utf-8")


def write_budget_csv(path: str | Path, decisions: Sequence[BudgetDecision]) -> None:
    destination = Path(path)
    destination.parent.mkdir(parents=True, exist_ok=True)
    with destination.open("w", newline="", encoding="utf-8") as handle:
        writer = csv.writer(handle)
        writer.writerow(
            [
                "budget_mmac_s",
                "within_budget",
                "cost_mmac_s",
                "utilization_pct",
                "taps",
                "active_objects",
                "group_mode",
                "group_count",
                "snr_db",
                "target_error_db",
                "leakage_db",
                "worst_listener_leakage_db",
                "matrix_spill_db",
            ]
        )
        for decision in decisions:
            plan = decision.selected
            utilization = plan.cost_mmac_s / decision.budget_mmac_s * 100.0
            writer.writerow(
                [
                    f"{decision.budget_mmac_s:.6f}",
                    int(decision.within_budget),
                    f"{plan.cost_mmac_s:.6f}",
                    f"{utilization:.6f}",
                    plan.config.taps,
                    plan.config.active_objects,
                    plan.config.group_mode,
                    plan.group_count,
                    f"{plan.metrics.snr_db:.6f}",
                    f"{plan.metrics.target_error_db:.6f}",
                    f"{plan.metrics.leakage_db:.6f}",
                    f"{plan.metrics.worst_listener_leakage_db:.6f}",
                    f"{plan.metrics.matrix_spill_db:.6f}",
                ]
            )


def format_budget_table(decisions: Sequence[BudgetDecision]) -> str:
    header = (
        "budget  within  cost    taps  objs  groups  SNRdB   targetdB  leakdB  worstLeakdB"
    )
    lines = [header]
    for decision in decisions:
        plan = decision.selected
        lines.append(
            f"{decision.budget_mmac_s:>6.1f}  "
            f"{str(decision.within_budget):>6}  "
            f"{plan.cost_mmac_s:>4.1f}  "
            f"{plan.config.taps:>4}  "
            f"{plan.config.active_objects:>4}  "
            f"{plan.group_count:>6}  "
            f"{plan.metrics.snr_db:>6.2f}  "
            f"{plan.metrics.target_error_db:>8.2f}  "
            f"{plan.metrics.leakage_db:>6.2f}  "
            f"{plan.metrics.worst_listener_leakage_db:>10.2f}"
        )
    return "\n".join(lines)
