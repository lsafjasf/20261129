"""Capability matrix and pre-start validation of playback requests."""

from __future__ import annotations

from dataclasses import dataclass, field

from .models import ColorDepth, Resolution, RobustnessLevel


@dataclass(frozen=True)
class CapabilityEntry:
    """What the device can do at one robustness level."""

    level: RobustnessLevel
    max_resolution: Resolution
    max_color_depth: ColorDepth
    protected_path: bool = False

    def __post_init__(self) -> None:
        if self.level.requires_protected_path and not self.protected_path:
            raise ValueError(
                f"{self.level.name} requires a protected path; entry is inconsistent"
            )

    def supports(self, resolution: Resolution, depth: ColorDepth) -> bool:
        return resolution.fits_within(self.max_resolution) and depth <= self.max_color_depth


@dataclass(frozen=True)
class PlaybackRequest:
    """A desired playback combination, checked before startup."""

    resolution: Resolution
    color_depth: ColorDepth = ColorDepth.BIT_8
    min_robustness: RobustnessLevel = RobustnessLevel.NONE


@dataclass(frozen=True)
class ValidationResult:
    """Outcome of checking a request against the matrix."""

    ok: bool
    violations: tuple[str, ...] = ()
    selected_level: RobustnessLevel | None = None
    protected_path: bool = False


@dataclass
class CapabilityMatrix:
    """Device capability table: one entry per supported robustness level."""

    entries: dict[RobustnessLevel, CapabilityEntry] = field(default_factory=dict)

    def add(self, entry: CapabilityEntry) -> None:
        self.entries[entry.level] = entry

    def strongest_level(self) -> RobustnessLevel | None:
        return max(self.entries) if self.entries else None

    def validate(self, request: PlaybackRequest) -> ValidationResult:
        """Check a request pre-start; never raises, reports all violations."""
        violations: list[str] = []

        if request.min_robustness.requires_protected_path and not any(
            e.protected_path for e in self.entries.values()
        ):
            violations.append(
                f"request needs protected path ({request.min_robustness.name}) "
                "but device exposes no protected video path"
            )

        candidates = [
            e for lvl, e in sorted(self.entries.items()) if lvl >= request.min_robustness
        ]
        satisfiable = [e for e in candidates if e.supports(request.resolution, request.color_depth)]

        if not candidates:
            violations.append(
                f"no robustness level >= {request.min_robustness.name} available on device"
            )
        elif not satisfiable:
            best = max(candidates, key=lambda e: (e.max_resolution.pixels, e.max_color_depth))
            violations.append(
                f"{request.resolution} / {request.color_depth.name} exceeds device limits "
                f"at robustness >= {request.min_robustness.name} "
                f"(max {best.max_resolution} / {best.max_color_depth.name} at {best.level.name})"
            )

        if violations:
            return ValidationResult(ok=False, violations=tuple(violations))

        chosen = satisfiable[0]
        return ValidationResult(
            ok=True,
            selected_level=chosen.level,
            protected_path=chosen.protected_path,
        )
