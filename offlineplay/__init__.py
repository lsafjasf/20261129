"""Tamper-evident offline license, playback-position and clock evidence stack.

The local wall clock is never treated as a root of trust. Every decision is
derived from an append-only, hash-chained, HMAC-signed evidence log that can be
replayed and verified. See ``offlineplay.policy`` for the resume/read-only
decision engine.
"""

from .clock import ClockController, ClockReading, SimulatedClock, TrustedInterval
from .device import OfflineDevice
from .evidence import EvidenceLog, TamperError
from .license import LicenseService
from .position import PositionService
from .policy import PolicyEngine, Verdict

__all__ = [
    "ClockController",
    "ClockReading",
    "EvidenceLog",
    "LicenseService",
    "OfflineDevice",
    "PolicyEngine",
    "PositionService",
    "SimulatedClock",
    "TamperError",
    "TrustedInterval",
    "Verdict",
]
