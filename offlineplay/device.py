"""High-level device facade wiring evidence, clock, license and position."""

from __future__ import annotations

from .clock import ClockController, ClockSource
from .evidence import EvidenceLog, open_evidence_log
from .keystore import KeyStore
from .license import LicenseService
from .policy import PolicyEngine, Verdict
from .position import PositionService


class OfflineDevice:
    """A single device's persistent offline playback state."""

    def __init__(self, state_dir: str, device_id: str, clock_source: ClockSource):
        self._keystore, self._log = open_evidence_log(state_dir, device_id)
        self._clock = ClockController(self._log, clock_source)
        self._licenses = LicenseService(self._log)
        self._positions = PositionService(self._log)
        self._policy = PolicyEngine(
            self._clock, self._licenses, self._positions, self._log
        )

    @property
    def evidence(self) -> EvidenceLog:
        return self._log

    @property
    def clock(self) -> ClockController:
        return self._clock

    @property
    def licenses(self) -> LicenseService:
        return self._licenses

    @property
    def positions(self) -> PositionService:
        return self._positions

    def heartbeat(self, note: str = ""):
        """Sample clock evidence; call on boot, periodically and before play."""
        return self._clock.sample_reading(note=note)

    def anchor_trusted_time(self, low: float, high: float, source: str):
        reading = self._clock.sample_reading(note="pre-anchor")
        return self._clock.add_anchor(low, high, source, reading.record_seq)

    def record_playback(self, media_id: str, position_ms: int, duration_ms: int,
                        seek_token: str | None = None):
        reading = self._clock.sample_reading(note="playback-sample")
        return self._positions.record_sample(
            media_id, position_ms, duration_ms, reading, seek_token
        )

    def decide(self, media_id: str) -> Verdict:
        # On tainted storage appending is impossible; evaluate directly so the
        # engine returns its read-only TAMPER_DETECTED verdict.
        if not self._log.tainted:
            self._clock.sample_reading(note="decision")
        return self._policy.evaluate(media_id)

