"""Domain error hierarchy."""


class OfflinePlayError(Exception):
    """Base class for all domain errors."""


class TamperError(OfflinePlayError):
    """Evidence storage fails integrity verification.

    The device must not make any granting decision from tainted state; the
    policy engine falls back to read-only with a TAMPER_DETECTED reason.
    """


class SequenceError(OfflinePlayError):
    """An operation was attempted against an unexpected log position."""


class ClockError(OfflinePlayError):
    """Clock subsystem received an unusable reading."""


class LicenseError(OfflinePlayError):
    """License state is missing or inconsistent."""


class PositionError(OfflinePlayError):
    """Playback position evidence is inconsistent."""

