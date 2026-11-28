"""Player facade: rejects unsatisfiable requests before startup and
reports whether playback used the normal or the protected path."""

from __future__ import annotations

from dataclasses import dataclass
from enum import Enum, auto

from .matrix import CapabilityMatrix, PlaybackRequest, ValidationResult


class UnsatisfiableRequestError(Exception):
    """Raised pre-start when no matrix entry can satisfy the request."""

    def __init__(self, result: ValidationResult) -> None:
        self.result = result
        super().__init__("; ".join(result.violations))


class PlaybackOutcome(Enum):
    """How a started playback actually ran."""

    NORMAL_DECODE_OK = auto()      # Decoded via the regular (unprotected) pipeline.
    PROTECTED_PATH_OK = auto()     # Decoded/rendered inside the protected video path.


@dataclass(frozen=True)
class PlaybackResult:
    outcome: PlaybackOutcome
    validation: ValidationResult

    @property
    def used_protected_path(self) -> bool:
        return self.outcome is PlaybackOutcome.PROTECTED_PATH_OK


class Player:
    """Validates requests against the device matrix before starting playback."""

    def __init__(self, matrix: CapabilityMatrix) -> None:
        self._matrix = matrix

    def check(self, request: PlaybackRequest) -> ValidationResult:
        """Pre-start capability check; inspect before committing to playback."""
        return self._matrix.validate(request)

    def start(self, request: PlaybackRequest) -> PlaybackResult:
        """Validate, then start. Unsatisfiable combos are rejected before any
        decoder or license resources are acquired."""
        result = self._matrix.validate(request)
        if not result.ok:
            raise UnsatisfiableRequestError(result)

        outcome = (
            PlaybackOutcome.PROTECTED_PATH_OK
            if result.protected_path
            else PlaybackOutcome.NORMAL_DECODE_OK
        )
        return PlaybackResult(outcome=outcome, validation=result)
