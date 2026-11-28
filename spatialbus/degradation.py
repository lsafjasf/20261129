from __future__ import annotations

from dataclasses import dataclass
from functools import lru_cache
import math
from typing import Sequence

from .bus import BusTransfer, evaluate_bus_frequency, stack_listener_responses
from .dsp import circular_mean_deg, truncated_fir_probe
from .evaluation import PlanMetrics, aggregate_metrics
from .geometry import Listener, Scene, Vec3
from .model import AcousticModel, ComplexMatrix, HrtfModel


FULL_TAPS = 64
MIN_TAPS = 8
TAP_CHOICES = (MIN_TAPS, 12, 16, 24, 32, 48, FULL_TAPS)
GROUP_MODES = ("individual", "pairs", "shared")


@dataclass(frozen=True, slots=True)
class RenderConfig:
    taps: int = FULL_TAPS
    active_objects: int = 0
    group_mode: str = "individual"

    def normalized(self, scene: Scene) -> RenderConfig:
        active = self.active_objects or len(scene.sources)
        active = max(1, min(active, len(scene.sources)))
        if self.group_mode not in GROUP_MODES:
            raise ValueError(f"unknown group mode: {self.group_mode}")
        return RenderConfig(self.taps, active, self.group_mode)

    @property
    def label(self) -> str:
        return f"{self.group_mode}/m{self.active_objects}/t{self.taps}"


@dataclass(frozen=True, slots=True)
class GroupPlan:
    members: tuple[tuple[int, ...], ...]
    representatives: tuple[Listener, ...]

    def representative_for(self, listener_index: int) -> Listener:
        for members, representative in zip(self.members, self.representatives):
            if listener_index in members:
                return representative
        raise IndexError(listener_index)


def _centroid_listener(scene: Scene, indices: Sequence[int], group_id: str) -> Listener:
    positions = [scene.listeners[index].position for index in indices]
    position = Vec3(
        sum(item.x for item in positions) / len(positions),
        sum(item.y for item in positions) / len(positions),
        sum(item.z for item in positions) / len(positions),
    )
    yaw = circular_mean_deg([scene.listeners[index].yaw_deg for index in indices])
    return scene.listeners[indices[0]].with_pose(position, yaw, group_id)


def build_group_plan(scene: Scene, mode: str) -> GroupPlan:
    if mode not in GROUP_MODES:
        raise ValueError(f"unknown group mode: {mode}")
    count = len(scene.listeners)
    if mode == "individual":
        members = tuple((index,) for index in range(count))
    elif mode == "shared":
        members = (tuple(range(count)),)
    else:
        ordered = sorted(range(count), key=lambda index: (scene.listeners[index].position.x, scene.listeners[index].position.y))
        members = tuple(tuple(ordered[start : start + 2]) for start in range(0, count, 2))
    representatives = tuple(
        _centroid_listener(scene, group, f"group:{mode}:{group_index}")
        for group_index, group in enumerate(members)
    )
    return GroupPlan(members=members, representatives=representatives)


def select_source_indices(scene: Scene, hrtf: HrtfModel, count: int, frequency_hz: float = 1000.0) -> tuple[int, ...]:
    scores = []
    for source_index, source in enumerate(scene.sources):
        energy = 0.0
        for listener in scene.listeners:
            response = hrtf.response_matrix(listener, frequency_hz, (source,))
            energy += sum(abs(value) ** 2 for row in response for value in row)
        scores.append((source.priority * energy, source_index))
    ranked = sorted(scores, key=lambda item: (-item[0], item[1]))
    return tuple(sorted(index for _, index in ranked[:count]))


@dataclass(frozen=True, slots=True)
class PlanEvaluation:
    config: RenderConfig
    cost_mmac_s: float
    metrics: PlanMetrics
    transfers: tuple[BusTransfer, ...]
    active_source_ids: tuple[str, ...]
    group_count: int


def estimate_cost_mmac_s(
    scene: Scene,
    config: RenderConfig,
    sample_rate_hz: int,
    fft_size: int,
    hop_size: int,
) -> float:
    normalized = config.normalized(scene)
    groups = len(build_group_plan(scene, normalized.group_mode).members)
    bins_per_sample = (fft_size / 2 + 1) / hop_size
    complex_macs = 4
    hrtf_macs = sample_rate_hz * groups * normalized.active_objects * 2 * normalized.taps
    speaker_macs = sample_rate_hz * len(scene.listeners) * 4 * bins_per_sample * complex_macs
    crosstalk_macs = sample_rate_hz * 16 * bins_per_sample * complex_macs
    return (hrtf_macs + speaker_macs + crosstalk_macs) / 1_000_000.0


class BudgetRenderer:
    """Evaluate full and degraded render plans on one shared probe grid."""

    def __init__(
        self,
        scene: Scene,
        sample_rate_hz: int,
        fft_size: int,
        hop_size: int,
        probe_indices: Sequence[int],
        probe_frequencies_hz: Sequence[float],
        full_taps: int = FULL_TAPS,
    ) -> None:
        self.scene = scene
        self.sample_rate_hz = sample_rate_hz
        self.fft_size = fft_size
        self.hop_size = hop_size
        self.probe_indices = tuple(probe_indices)
        self.probe_frequencies_hz = tuple(probe_frequencies_hz)
        self.full_taps = full_taps
        self.hrtf = HrtfModel(scene)
        self.acoustic = AcousticModel(scene)
        self._group_plans: dict[str, GroupPlan] = {}
        self._active_sources: dict[int, tuple[int, ...]] = {}
        self._analytic_cache: dict[tuple[str, str, str], tuple[complex, ...]] = {}
        self._fir_cache: dict[tuple[str, str, str, int], tuple[complex, ...]] = {}
        self._evaluations: dict[RenderConfig, PlanEvaluation] = {}
        self._ideal_reference: tuple[ComplexMatrix, ...] | None = None

    def group_plan(self, mode: str) -> GroupPlan:
        if mode not in self._group_plans:
            self._group_plans[mode] = build_group_plan(self.scene, mode)
        return self._group_plans[mode]

    def active_sources(self, count: int) -> tuple[int, ...]:
        if count not in self._active_sources:
            self._active_sources[count] = select_source_indices(self.scene, self.hrtf, count)
        return self._active_sources[count]

    def _analytic_values(self, listener: Listener, source_index: int, ear_side: str) -> tuple[complex, ...]:
        source = self.scene.sources[source_index]
        key = (listener.id, source.id, ear_side)
        if key not in self._analytic_cache:
            self._analytic_cache[key] = tuple(
                self.hrtf.ear_response(listener, source, ear_side, frequency)
                for frequency in self.probe_frequencies_hz
            )
        return self._analytic_cache[key]

    def _probe_values(self, listener: Listener, source_index: int, ear_side: str, taps: int) -> tuple[complex, ...]:
        if taps >= self.full_taps:
            return self._analytic_values(listener, source_index, ear_side)
        source = self.scene.sources[source_index]
        key = (listener.id, source.id, ear_side, taps)
        if key not in self._fir_cache:
            self._fir_cache[key] = truncated_fir_probe(
                lambda frequency: self.hrtf.ear_response(listener, source, ear_side, frequency),
                sample_rate_hz=self.sample_rate_hz,
                fft_size=self.fft_size,
                taps=taps,
                probe_indices=self.probe_indices,
            )
        return self._fir_cache[key]

    def _listener_responses(
        self,
        config: RenderConfig,
        plan: GroupPlan,
        active_indices: tuple[int, ...],
        frequency_index: int,
    ) -> list[ComplexMatrix]:
        responses: list[ComplexMatrix] = []
        for listener_index in range(len(self.scene.listeners)):
            representative = plan.representative_for(listener_index)
            left: list[complex] = []
            right: list[complex] = []
            for source_index in range(len(self.scene.sources)):
                if source_index not in active_indices:
                    left.append(0j)
                    right.append(0j)
                    continue
                left.append(self._probe_values(representative, source_index, "L", config.taps)[frequency_index])
                right.append(self._probe_values(representative, source_index, "R", config.taps)[frequency_index])
            responses.append((tuple(left), tuple(right)))
        return responses

    def ideal_reference(self) -> tuple[ComplexMatrix, ...]:
        if self._ideal_reference is None:
            self._ideal_reference = tuple(
                stack_listener_responses(
                    [self.hrtf.response_matrix(listener, frequency) for listener in self.scene.listeners]
                )
                for frequency in self.probe_frequencies_hz
            )
        return self._ideal_reference

    def evaluate(self, config: RenderConfig) -> PlanEvaluation:
        normalized = config.normalized(self.scene)
        if normalized in self._evaluations:
            return self._evaluations[normalized]
        plan = self.group_plan(normalized.group_mode)
        active = self.active_sources(normalized.active_objects)
        transfers = []
        for frequency_index, frequency in enumerate(self.probe_frequencies_hz):
            responses = self._listener_responses(normalized, plan, active, frequency_index)
            transfers.append(evaluate_bus_frequency(self.scene, self.acoustic, responses, frequency))
        metrics = aggregate_metrics(
            self.scene,
            self.acoustic,
            transfers,
            self.probe_frequencies_hz,
            self.ideal_reference(),
        )
        result = PlanEvaluation(
            config=normalized,
            cost_mmac_s=estimate_cost_mmac_s(
                self.scene,
                normalized,
                self.sample_rate_hz,
                self.fft_size,
                self.hop_size,
            ),
            metrics=metrics,
            transfers=tuple(transfers),
            active_source_ids=tuple(self.scene.sources[index].id for index in active),
            group_count=len(plan.members),
        )
        self._evaluations[normalized] = result
        return result

    def candidates(self) -> tuple[RenderConfig, ...]:
        configs: set[RenderConfig] = set()
        for taps in TAP_CHOICES:
            for active in range(1, len(self.scene.sources) + 1):
                for mode in GROUP_MODES:
                    configs.add(RenderConfig(taps, active, mode).normalized(self.scene))
        return tuple(sorted(configs, key=lambda item: (item.taps, item.active_objects, item.group_mode)))

    def reference(self) -> PlanEvaluation:
        return self.evaluate(RenderConfig(FULL_TAPS, len(self.scene.sources), "individual"))


@dataclass(frozen=True, slots=True)
class BudgetDecision:
    budget_mmac_s: float
    selected: PlanEvaluation
    within_budget: bool
    feasible_candidates: int


def decide_under_budget(renderer: BudgetRenderer, budget_mmac_s: float) -> BudgetDecision:
    candidates = [renderer.evaluate(config) for config in renderer.candidates()]
    feasible = [candidate for candidate in candidates if candidate.cost_mmac_s <= budget_mmac_s + 1e-9]
    if feasible:
        best = max(
            feasible,
            key=lambda item: (
                -item.metrics.target_error_db,
                item.metrics.snr_db,
                -item.cost_mmac_s,
            ),
        )
        return BudgetDecision(budget_mmac_s, best, True, len(feasible))
    fallback = min(candidates, key=lambda item: (item.cost_mmac_s, item.config.taps, item.config.active_objects))
    return BudgetDecision(budget_mmac_s, fallback, False, 0)
