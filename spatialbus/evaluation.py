from __future__ import annotations

from dataclasses import dataclass
import math
from typing import Sequence

from .bus import BusTransfer
from .geometry import Scene
from .model import AcousticModel


def _energy(matrix: Sequence[Sequence[complex]]) -> float:
    return sum(abs(value) ** 2 for row in matrix for value in row)


def _db(numerator: float, denominator: float, floor: float = 1e-30) -> float:
    if numerator <= 0.0:
        return -300.0
    return max(-300.0, 10.0 * math.log10(numerator / max(denominator, floor)))


@dataclass(frozen=True, slots=True)
class PlanMetrics:
    snr_db: float
    target_error_db: float
    leakage_db: float
    worst_listener_leakage_db: float
    matrix_spill_db: float
    matrix_spill_path: str
    desired_energy_db: float
    error_energy_db: float
    leakage_energy_db: float


def aggregate_metrics(
    scene: Scene,
    acoustic: AcousticModel,
    transfers: Sequence[BusTransfer],
    frequencies_hz: Sequence[float],
    reference_desired: Sequence[Sequence[Sequence[complex]]],
) -> PlanMetrics:
    if len(transfers) != len(frequencies_hz):
        raise ValueError("one bus transfer is required per probe frequency")
    if len(reference_desired) != len(frequencies_hz):
        raise ValueError("one ideal response matrix is required per probe frequency")

    desired_energy = 0.0
    error_energy = 0.0
    local_error_energy = 0.0
    leakage_energy = 0.0
    listener_desired = [0.0 for _ in scene.listeners]
    listener_leak = [0.0 for _ in scene.listeners]

    for transfer, reference in zip(transfers, reference_desired):
        desired_energy += _energy(reference)
        for row in range(len(reference)):
            listener_index = row // 2
            listener_desired[listener_index] += sum(abs(value) ** 2 for value in reference[row])
            listener_leak[listener_index] += sum(abs(value) ** 2 for value in transfer.leak[row])
            for column in range(len(reference[row])):
                error = transfer.rendered[row][column] - reference[row][column]
                local_error = transfer.local[row][column] - reference[row][column]
                error_energy += abs(error) ** 2
                local_error_energy += abs(local_error) ** 2
        leakage_energy += _energy(transfer.leak)

    worst_listener = max(
        (
            _db(listener_leak[index], listener_desired[index])
            for index in range(len(scene.listeners))
        ),
        default=-300.0,
    )
    matrix_spill_db, matrix_path = _matrix_spill(acoustic, frequencies_hz)
    return PlanMetrics(
        snr_db=_db(desired_energy, error_energy),
        target_error_db=_db(local_error_energy, desired_energy),
        leakage_db=_db(leakage_energy, desired_energy),
        worst_listener_leakage_db=worst_listener,
        matrix_spill_db=matrix_spill_db,
        matrix_spill_path=matrix_path,
        desired_energy_db=_db(desired_energy, 1.0),
        error_energy_db=_db(error_energy, 1.0),
        leakage_energy_db=_db(leakage_energy, 1.0),
    )


def _matrix_spill(acoustic: AcousticModel, frequencies_hz: Sequence[float]) -> tuple[float, str]:
    ears = acoustic.ears()
    speakers = acoustic.speakers()
    worst_ratio = 0.0
    worst_label = "none"
    for frequency_hz in frequencies_hz:
        matrix = acoustic.crosstalk_matrix(frequency_hz)
        for ear_index, ear in enumerate(ears):
            own = [
                abs(matrix[ear_index][speaker_index])
                for speaker_index, speaker in enumerate(speakers)
                if speaker.listener_id == ear.listener_id
            ]
            direct = max(own, default=0.0)
            for speaker_index, speaker in enumerate(speakers):
                if speaker.listener_id == ear.listener_id:
                    continue
                ratio = abs(matrix[ear_index][speaker_index]) / max(direct, 1e-30)
                if ratio > worst_ratio:
                    worst_ratio = ratio
                    worst_label = f"{speaker.id}->{ear.id}@{frequency_hz:.0f}Hz"
    return _db(worst_ratio, 1.0), worst_label
