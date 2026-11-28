"""Per-frame coverage and bandwidth accounting."""

from __future__ import annotations

import json
from dataclasses import asdict, dataclass, field


@dataclass
class FrameMetric:
    frame: int
    time_s: float
    yaw: float
    pitch: float
    predicted_yaw: float
    predicted_pitch: float
    yaw_velocity: float
    pitch_velocity: float
    speed: float
    prediction_horizon_s: float
    confidence: float
    stopped: bool
    prefetch_radius: int
    required_tiles: int
    high_quality_tiles: int
    fallback_tiles: int
    coverage: float
    base_coverage: float
    fetched_tiles: int
    fetched_bytes: int
    high_quality_bytes: int
    base_bytes: int
    extra_bytes: int
    mismatched: bool
    backoff_level: int
    extra_tiles: list[str] = field(default_factory=list)

    @property
    def extra_bandwidth_ratio(self) -> float:
        if self.fetched_bytes <= 0:
            return 0.0
        return self.extra_bytes / self.fetched_bytes

    def to_json(self) -> str:
        return json.dumps(asdict(self), ensure_ascii=False)


class MetricsLog:
    """Collects frame records and summarises the run."""

    def __init__(self) -> None:
        self.frames: list[FrameMetric] = []

    def record(self, metric: FrameMetric) -> None:
        self.frames.append(metric)

    def write_jsonl(self, path: str) -> None:
        with open(path, "w", encoding="utf-8") as handle:
            for metric in self.frames:
                handle.write(metric.to_json())
                handle.write("\n")

    def summary(self) -> dict[str, float]:
        if not self.frames:
            return {}
        count = len(self.frames)
        total_fetched = sum(frame.fetched_bytes for frame in self.frames)
        total_extra = sum(frame.extra_bytes for frame in self.frames)
        total_hq = sum(frame.high_quality_bytes for frame in self.frames)
        total_base = sum(frame.base_bytes for frame in self.frames)
        mismatches = sum(1 for frame in self.frames if frame.mismatched)
        fallback_frames = sum(1 for frame in self.frames
                              if frame.fallback_tiles > 0)
        stop_frames = sum(1 for frame in self.frames if frame.stopped)
        return {
            "frames": count,
            "mean_coverage": sum(f.coverage for f in self.frames) / count,
            "min_coverage": min(f.coverage for f in self.frames),
            "mean_base_coverage":
                sum(f.base_coverage for f in self.frames) / count,
            "total_fetched_bytes": total_fetched,
            "total_high_quality_bytes": total_hq,
            "total_base_bytes": total_base,
            "total_extra_bytes": total_extra,
            "extra_bandwidth_ratio":
                total_extra / total_fetched if total_fetched else 0.0,
            "mismatch_frames": mismatches,
            "mismatch_rate": mismatches / count,
            "fallback_frames": fallback_frames,
            "stop_frames": stop_frames,
            "mean_prefetch_radius":
                sum(f.prefetch_radius for f in self.frames) / count,
        }
