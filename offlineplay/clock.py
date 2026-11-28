"""Device clock evidence and trusted-time reconstruction.

The local wall clock (RTC) can be reset to a factory date, so it is never a
trust root. Two independent evidence streams are maintained instead:

* ``clock_reading`` records each observed wall reading together with a
  monotonic accumulator that survives reboots. Wall-time regressions are
  detected and recorded as ``clock_rollback`` evidence rather than trusted.
* ``clock_anchor`` records a time range attested by an external trust source
  (NTP, license server, signed server response). Combined with the monotonic
  accumulator it yields a trusted interval ``[low, high]`` for "now".

License decisions use the interval, never the raw wall clock.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import Protocol

from .errors import ClockError
from .evidence import EvidenceLog, Record

EVENT_READING = "clock_reading"
EVENT_ANCHOR = "clock_anchor"
EVENT_ROLLBACK = "clock_rollback"


class ClockSource(Protocol):
    """Hardware/OS clock abstraction (injectable for simulation and tests)."""

    def wall_now(self) -> float:
        """Current wall-clock seconds since epoch; may jump or roll back."""

    def monotonic_now(self) -> float:
        """Cumulative monotonic seconds since current boot, never negative."""


@dataclass
class SimulatedClock:
    """Deterministic clock source for demos and tests."""

    wall: float
    boot_mono: float = 0.0

    def __post_init__(self) -> None:
        # A simulated device starts its monotonic counter at a positive value,
        # mirroring real hardware whose uptime is nonzero at first read.
        if self.boot_mono == 0.0:
            self.boot_mono = 1000.0

    def wall_now(self) -> float:
        return self.wall

    def monotonic_now(self) -> float:
        return self.boot_mono

    def advance(self, wall_seconds: float, mono_seconds: float | None = None) -> None:
        if mono_seconds is None:
            mono_seconds = wall_seconds
        if mono_seconds < 0:
            raise ClockError("monotonic advance cannot be negative")
        self.wall += wall_seconds
        self.boot_mono += mono_seconds

    def reset_wall(self, factory_wall: float) -> None:
        """Factory RTC reset: wall clock jumps backwards, monotonic survives."""
        self.wall = factory_wall


@dataclass(frozen=True)
class ClockReading:
    wall: float
    monotonic: int
    record_seq: int


@dataclass(frozen=True)
class TrustedInterval:
    """Inclusive-ish bounds on the current trusted time.

    ``low``/``high`` of ``None`` means unbounded on that side.
    """

    low: float | None
    high: float | None
    bounded: bool
    anchored: bool
    rollback_count: int
    anchor_monotonic: int | None = None

    def contains(self, moment: float) -> bool:
        if self.low is not None and moment < self.low:
            return False
        if self.high is not None and moment > self.high:
            return False
        return True

    def definitely_before(self, moment: float) -> bool:
        return self.high is not None and self.high < moment

    def definitely_after(self, moment: float) -> bool:
        return self.low is not None and self.low > moment


class ClockController:
    """Reconstructs clock state from evidence and records new clock facts."""

    def __init__(self, log: EvidenceLog, source: ClockSource, rollback_skew: float = 5.0):
        self._log = log
        self._source = source
        self._rollback_skew = rollback_skew
        self._mono = 0
        self._last_wall: float | None = None
        self._rollback_count = 0
        self._anchor_count = 0
        self._last_boot_mono = 0.0
        self._boot_offset = 0
        self._replay()

    def _replay(self) -> None:
        for record in self._log.replay():
            if record.event_type == EVENT_READING:
                self._mono = int(record.payload["monotonic"])
                self._last_wall = float(record.payload["wall"])
            elif record.event_type == EVENT_ROLLBACK:
                self._rollback_count += 1
            elif record.event_type == EVENT_ANCHOR:
                self._anchor_count += 1
        if self._mono:
            # A fresh OS monotonic source starts near zero after reboot; the
            # persisted accumulator is the offset so monotonic time continues
            # across factory resets.
            self._boot_offset = self._mono

    # ------------------------------------------------------------- recording
    def sample_reading(self, note: str = "") -> ClockReading:
        """Observe the current RTC and accumulate monotonic uptime.

        A wall value earlier than the previous observation (beyond skew) is
        recorded as rollback evidence and flagged, but never silently trusted.
        """
        boot_mono = self._source.monotonic_now()
        delta = boot_mono - self._last_boot_mono
        if delta < 0:
            raise ClockError("monotonic source regressed within a boot")
        self._last_boot_mono = boot_mono
        self._mono = max(self._mono, self._boot_offset + int(boot_mono))
        wall = self._source.wall_now()
        rolled_back = (
            self._last_wall is not None
            and wall + self._rollback_skew < self._last_wall
        )
        record = self._log.append(
            EVENT_READING,
            {"wall": wall, "monotonic": self._mono, "note": note},
        )
        if rolled_back:
            self._log.append(
                EVENT_ROLLBACK,
                {
                    "observed_wall": wall,
                    "previous_wall": self._last_wall,
                    "at_monotonic": self._mono,
                },
            )
            self._rollback_count += 1
        self._last_wall = wall
        return ClockReading(wall=wall, monotonic=self._mono, record_seq=record.seq)

    def add_anchor(self, low: float, high: float, source: str, ref_seq: int) -> Record:
        """Record an externally attested time range (NTP/server signed claim)."""
        if low > high:
            raise ClockError("trusted anchor low bound exceeds high bound")
        record = self._log.append(
            EVENT_ANCHOR,
            {
                "low": low,
                "high": high,
                "source": source,
                "ref_seq": ref_seq,
                "at_monotonic": self._mono,
            },
        )
        self._anchor_count += 1
        return record

    # ------------------------------------------------------------ estimation
    def _anchor_events(self) -> list[Record]:
        return list(self._log.replay(EVENT_ANCHOR))

    def trusted_interval(self) -> TrustedInterval:
        anchors = self._anchor_events()
        if not anchors:
            return TrustedInterval(
                low=None,
                high=None,
                bounded=False,
                anchored=False,
                rollback_count=self._rollback_count,
                anchor_monotonic=None,
            )
        latest = max(
            anchors,
            key=lambda record: (record.payload["at_monotonic"], record.seq),
        )
        payload = latest.payload
        elapsed = self._mono - int(payload["at_monotonic"])
        low = float(payload["low"]) + elapsed
        high = float(payload["high"]) + elapsed
        anchor_mono = int(payload["at_monotonic"])
        later_rollback = any(
            record.event_type == EVENT_ROLLBACK
            and record.payload["at_monotonic"] >= anchor_mono
            for record in self._log.replay()
        )
        if not later_rollback and self._last_wall is not None:
            # RTC has behaved monotonically since the anchor: it may run fast,
            # so it only tightens the upper bound, never the lower bound.
            rtc_high = self._last_wall + self._rollback_skew
            if rtc_high >= low:
                high = min(high, rtc_high)
        return TrustedInterval(
            low=low,
            high=high,
            bounded=True,
            anchored=True,
            rollback_count=self._rollback_count,
            anchor_monotonic=anchor_mono,
        )

    @property
    def monotonic(self) -> int:
        return self._mono

    @property
    def last_wall(self) -> float | None:
        return self._last_wall

    @property
    def rollback_count(self) -> int:
        return self._rollback_count

    @property
    def anchor_count(self) -> int:
        return self._anchor_count

