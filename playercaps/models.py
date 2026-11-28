"""Core enumerations and value types for the capability matrix."""

from __future__ import annotations

from dataclasses import dataclass
from enum import IntEnum


class ColorDepth(IntEnum):
    """Per-channel color depth in bits."""

    BIT_8 = 8
    BIT_10 = 10
    BIT_12 = 12


class RobustnessLevel(IntEnum):
    """Content-protection robustness, ordered weakest to strongest.

    Mirrors the common DRM robustness ladder (e.g. Widevine L3 -> L1):
    everything in software up to full hardware-protected decode and render.
    """

    NONE = 0          # Clear content, no protection required.
    SW_CRYPTO = 1     # Software cryptography, software decode.
    SW_DECODE = 2     # Software crypto, decode not required to be protected.
    HW_CRYPTO = 3     # Hardware-backed cryptography.
    HW_DECODE = 4     # Hardware-protected decode pipeline.
    HW_ALL = 5        # Fully protected path: crypto, decode and render in secure hardware.

    @property
    def requires_protected_path(self) -> bool:
        return self >= RobustnessLevel.HW_CRYPTO


@dataclass(frozen=True)
class Resolution:
    """Pixel dimensions."""

    width: int
    height: int

    def __post_init__(self) -> None:
        if self.width <= 0 or self.height <= 0:
            raise ValueError("resolution dimensions must be positive")

    @property
    def pixels(self) -> int:
        return self.width * self.height

    def fits_within(self, ceiling: "Resolution") -> bool:
        return self.width <= ceiling.width and self.height <= ceiling.height

    def __str__(self) -> str:
        return f"{self.width}x{self.height}"


RESOLUTION_SD = Resolution(640, 480)
RESOLUTION_HD = Resolution(1280, 720)
RESOLUTION_FHD = Resolution(1920, 1080)
RESOLUTION_UHD = Resolution(3840, 2160)
