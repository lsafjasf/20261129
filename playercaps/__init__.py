"""Player capability matrix: resolution / color depth / robustness validation."""

from .models import ColorDepth, Resolution, RobustnessLevel
from .matrix import CapabilityEntry, CapabilityMatrix, PlaybackRequest, ValidationResult
from .player import PlaybackOutcome, PlaybackResult, Player, UnsatisfiableRequestError

__all__ = [
    "CapabilityEntry",
    "CapabilityMatrix",
    "ColorDepth",
    "PlaybackOutcome",
    "PlaybackRequest",
    "PlaybackResult",
    "Player",
    "Resolution",
    "RobustnessLevel",
    "UnsatisfiableRequestError",
    "ValidationResult",
]
