from __future__ import annotations

from dataclasses import dataclass
import math
from typing import Sequence

from .geometry import Ear, Listener, Scene, Source, Speaker, Vec3


ComplexMatrix = tuple[tuple[complex, ...], ...]


def invert_2x2(matrix: Sequence[Sequence[complex]]) -> ComplexMatrix:
    a, b = matrix[0]
    c, d = matrix[1]
    determinant = a * d - b * c
    if abs(determinant) < 1e-12:
        raise ValueError("singular 2x2 matrix")
    return (
        (d / determinant, -b / determinant),
        (-c / determinant, a / determinant),
    )


def matmul(left: Sequence[Sequence[complex]], right: Sequence[Sequence[complex]]) -> ComplexMatrix:
    if not left or not right or len(left[0]) != len(right):
        raise ValueError("incompatible matrix shapes")
    columns = len(right[0])
    return tuple(
        tuple(sum(left[row][k] * right[k][column] for k in range(len(right))) for column in range(columns))
        for row in range(len(left))
    )


def matrix_max_abs_error(left: Sequence[Sequence[complex]], right: Sequence[Sequence[complex]]) -> float:
    if len(left) != len(right):
        raise ValueError("matrix row count mismatch")
    return max(
        abs(left[row][column] - right[row][column])
        for row in range(len(left))
        for column in range(len(left[row]))
    )


def _head_shadow_factor(db: float, direction: float, frequency_hz: float) -> float:
    ramp = min(1.0, abs(frequency_hz) / 1500.0)
    attenuation_db = db * max(0.0, direction) * ramp
    return 10.0 ** (-attenuation_db / 20.0)


@dataclass(frozen=True, slots=True)
class HrtfModel:
    scene: Scene

    def local_direction(self, listener: Listener, source: Source) -> Vec3:
        return (source.position - listener.position).unit()

    def azimuth_elevation_deg(self, listener: Listener, source: Source) -> tuple[float, float]:
        direction = self.local_direction(listener, source)
        right, forward = listener.axes()
        azimuth = math.degrees(math.atan2(-direction.dot(right), direction.dot(forward)))
        horizontal = math.sqrt(direction.dot(right) ** 2 + direction.dot(forward) ** 2)
        elevation = math.degrees(math.atan2(direction.z, horizontal))
        return azimuth, elevation

    def ear_response(self, listener: Listener, source: Source, ear_side: str, frequency_hz: float) -> complex:
        if ear_side not in ("L", "R"):
            raise ValueError("ear_side must be L or R")
        direction = self.local_direction(listener, source)
        outward_left, outward_right = listener.ear_axes()
        outward = outward_left if ear_side == "L" else outward_right
        half_spacing = 0.5 * listener.ear_spacing_m
        speed = self.scene.speed_of_sound_m_s
        ear_position = listener.position + outward * half_spacing
        distance = (source.position - ear_position).norm()
        common_delay = half_spacing / speed
        delay = common_delay - direction.dot(outward) * half_spacing / speed
        gain = source.level * self.scene.reference_distance_m / max(distance, 0.1)
        shadow = _head_shadow_factor(listener.head_shadow_db, -direction.dot(outward), frequency_hz)
        phase = complex(math.cos(-2.0 * math.pi * frequency_hz * delay), math.sin(-2.0 * math.pi * frequency_hz * delay))
        return gain * shadow * phase

    def response_matrix(self, listener: Listener, frequency_hz: float, sources: Sequence[Source] | None = None) -> ComplexMatrix:
        selected = tuple(sources or self.scene.sources)
        left: list[complex] = []
        right: list[complex] = []
        for source in selected:
            left.append(self.ear_response(listener, source, "L", frequency_hz))
            right.append(self.ear_response(listener, source, "R", frequency_hz))
        return (tuple(left), tuple(right))


@dataclass(frozen=True, slots=True)
class AcousticModel:
    scene: Scene

    def speakers(self) -> tuple[Speaker, ...]:
        return self.scene.speakers()

    def ears(self) -> tuple[Ear, ...]:
        return self.scene.ears()

    def crosstalk_entry(self, ear: Ear, speaker: Speaker, frequency_hz: float) -> complex:
        speed = self.scene.speed_of_sound_m_s
        delta = ear.position - speaker.position
        distance = max(delta.norm(), 0.1)
        direction = delta.unit()
        listener = next(item for item in self.scene.listeners if item.id == ear.listener_id)
        outward_left, outward_right = listener.ear_axes()
        outward = outward_left if ear.side == "L" else outward_right
        absorption_db = self.scene.listener_absorption_db if speaker.listener_id != ear.listener_id else 0.0
        absorption = 10.0 ** (-absorption_db / 20.0)
        gain = self.scene.reference_distance_m / distance * absorption
        gain *= _head_shadow_factor(listener.head_shadow_db, direction.dot(outward), frequency_hz)
        phase = complex(math.cos(-2.0 * math.pi * frequency_hz * distance / speed), math.sin(-2.0 * math.pi * frequency_hz * distance / speed))
        return gain * phase

    def crosstalk_matrix(self, frequency_hz: float) -> ComplexMatrix:
        ears = self.ears()
        speakers = self.speakers()
        return tuple(
            tuple(self.crosstalk_entry(ear, speaker, frequency_hz) for speaker in speakers)
            for ear in ears
        )

    def local_crosstalk_matrix(self, listener_index: int, frequency_hz: float) -> ComplexMatrix:
        full = self.crosstalk_matrix(frequency_hz)
        rows = (2 * listener_index, 2 * listener_index + 1)
        columns = (2 * listener_index, 2 * listener_index + 1)
        return tuple(tuple(full[row][column] for column in columns) for row in rows)

    def speaker_matrix(self, listener_index: int, frequency_hz: float) -> ComplexMatrix:
        """Per-listener 2x2 XTC matrix, inverse of its local acoustic path."""
        return invert_2x2(self.local_crosstalk_matrix(listener_index, frequency_hz))

    def block_speaker_matrix(self, frequency_hz: float) -> ComplexMatrix:
        count = 2 * len(self.scene.listeners)
        result: list[list[complex]] = [[0j for _ in range(count)] for _ in range(count)]
        for listener_index in range(len(self.scene.listeners)):
            local = self.speaker_matrix(listener_index, frequency_hz)
            for row in range(2):
                for column in range(2):
                    result[2 * listener_index + row][2 * listener_index + column] = local[row][column]
        return tuple(tuple(row) for row in result)
