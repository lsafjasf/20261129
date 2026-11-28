from __future__ import annotations

from dataclasses import dataclass
from typing import Sequence

from .model import AcousticModel, ComplexMatrix, HrtfModel, matmul
from .geometry import Scene


def stack_listener_responses(responses: Sequence[ComplexMatrix]) -> ComplexMatrix:
    """Stack K listener 2xN HRTF matrices into one 2K x N matrix."""
    if not responses:
        raise ValueError("at least one listener response is required")
    rows: list[tuple[complex, ...]] = []
    for response in responses:
        if len(response) != 2:
            raise ValueError("each listener response must have two ear rows")
        rows.extend(response)
    return tuple(rows)


@dataclass(frozen=True, slots=True)
class BusTransfer:
    desired: ComplexMatrix
    rendered: ComplexMatrix
    local: ComplexMatrix
    leak: ComplexMatrix
    speaker_feeds: ComplexMatrix


def evaluate_bus_frequency(
    scene: Scene,
    acoustic: AcousticModel,
    listener_responses: Sequence[ComplexMatrix],
    frequency_hz: float,
) -> BusTransfer:
    """Evaluate the object bus -> per-listener speakers -> four physical ears.

    ``desired`` is the ideal per-listener HRTF target. ``leak`` contains only
    contributions from speakers owned by another listener. ``local`` contains
    contributions from the listener's own speaker pair.
    """
    if len(listener_responses) != len(scene.listeners):
        raise ValueError("one HRTF matrix is required per listener")
    desired = stack_listener_responses(listener_responses)
    full_crosstalk = acoustic.crosstalk_matrix(frequency_hz)
    speaker_matrix = acoustic.block_speaker_matrix(frequency_hz)
    feeds = matmul(speaker_matrix, desired)

    rendered = matmul(full_crosstalk, feeds)
    local_rows: list[tuple[complex, ...]] = []
    leak_rows: list[tuple[complex, ...]] = []
    for listener_index in range(len(scene.listeners)):
        ear_rows = (2 * listener_index, 2 * listener_index + 1)
        own_columns = ear_rows
        other_columns = tuple(
            index
            for index in range(2 * len(scene.listeners))
            if index not in own_columns
        )
        for row in ear_rows:
            local_rows.append(
                tuple(
                    sum(full_crosstalk[row][column] * feeds[column][source] for column in own_columns)
                    for source in range(len(desired[row]))
                )
            )
            leak_rows.append(
                tuple(
                    sum(full_crosstalk[row][column] * feeds[column][source] for column in other_columns)
                    for source in range(len(desired[row]))
                )
            )
    return BusTransfer(
        desired=desired,
        rendered=rendered,
        local=tuple(local_rows),
        leak=tuple(leak_rows),
        speaker_feeds=feeds,
    )
