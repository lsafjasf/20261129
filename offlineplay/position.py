"""Media playback sample positions as evidence.

Each sample records the media's own monotonic position (milliseconds within the
asset), the media duration, the wall reading and the device monotonic
accumulator at capture time, plus a hash of the previous sample for the same
media. Position regressions are not rewritten away: they are flagged as
``seek`` (user-initiated, with token) or ``regression`` (unexplained), and the
resume engine treats unexplained regressions as a contradiction requiring
read-only mode.
"""

from __future__ import annotations

from dataclasses import dataclass

from .evidence import EvidenceLog, Record
from .errors import PositionError

EVENT_SAMPLE = "position_sample"


@dataclass(frozen=True)
class PositionSample:
    record_seq: int
    media_id: str
    position_ms: int
    duration_ms: int
    wall: float
    monotonic: int
    prev_sample_seq: int | None
    prev_sample_hash: str | None
    kind: str
    seek_token: str | None

    @classmethod
    def from_record(cls, record: Record) -> "PositionSample":
        payload = record.payload
        return cls(
            record_seq=record.seq,
            media_id=payload["media_id"],
            position_ms=int(payload["position_ms"]),
            duration_ms=int(payload["duration_ms"]),
            wall=float(payload["wall"]),
            monotonic=int(payload["monotonic"]),
            prev_sample_seq=payload.get("prev_sample_seq"),
            prev_sample_hash=payload.get("prev_sample_hash"),
            kind=payload["kind"],
            seek_token=payload.get("seek_token"),
        )


@dataclass(frozen=True)
class PositionCheck:
    consistent: bool
    reason: str | None
    latest: PositionSample | None


class PositionService:
    def __init__(self, log: EvidenceLog):
        self._log = log
        self._samples: dict[str, list[PositionSample]] = {}
        self._replay()

    def _replay(self) -> None:
        for record in self._log.replay(EVENT_SAMPLE):
            sample = PositionSample.from_record(record)
            self._samples.setdefault(sample.media_id, []).append(sample)

    # ------------------------------------------------------------- mutation
    def record_sample(
        self,
        media_id: str,
        position_ms: int,
        duration_ms: int,
        reading,
        seek_token: str | None = None,
    ) -> Record:
        if position_ms < 0 or duration_ms < 0:
            raise PositionError("positions must be non-negative")
        if position_ms > duration_ms:
            raise PositionError("sample position exceeds media duration")
        history = self._samples.get(media_id, [])
        previous = history[-1] if history else None
        kind = "progress"
        if previous is not None and position_ms < previous.position_ms:
            kind = "seek" if seek_token else "regression"
        record = self._log.append(
            EVENT_SAMPLE,
            {
                "media_id": media_id,
                "position_ms": position_ms,
                "duration_ms": duration_ms,
                "wall": reading.wall,
                "monotonic": reading.monotonic,
                "prev_sample_seq": previous.record_seq if previous else None,
                "prev_sample_hash": self._chain_hash(previous),
                "kind": kind,
                "seek_token": seek_token,
            },
        )
        self._samples.setdefault(media_id, []).append(
            PositionSample.from_record(record)
        )
        return record

    @staticmethod
    def _chain_hash(sample: PositionSample | None) -> str | None:
        if sample is None:
            return None
        import hashlib

        body = f"{sample.media_id}:{sample.record_seq}:{sample.position_ms}"
        return hashlib.sha256(body.encode("utf-8")).hexdigest()

    # -------------------------------------------------------------- queries
    def samples_for(self, media_id: str) -> tuple[PositionSample, ...]:
        return tuple(self._samples.get(media_id, ()))

    def latest_for(self, media_id: str) -> PositionSample | None:
        history = self._samples.get(media_id)
        return history[-1] if history else None

    def verify_chain(self, media_id: str) -> PositionCheck:
        history = self._samples.get(media_id, [])
        if not history:
            return PositionCheck(True, None, None)
        previous: PositionSample | None = None
        for sample in history:
            expected_seq = previous.record_seq if previous else None
            if sample.prev_sample_seq != expected_seq:
                return PositionCheck(False, "POSITION_CHAIN_BROKEN", sample)
            expected_hash = self._chain_hash(previous)
            if sample.prev_sample_hash != expected_hash:
                return PositionCheck(False, "POSITION_CHAIN_BROKEN", sample)
            if previous is not None and sample.duration_ms != previous.duration_ms:
                return PositionCheck(False, "POSITION_DURATION_MISMATCH", sample)
            if sample.kind == "regression":
                return PositionCheck(False, "POSITION_UNEXPLAINED_REGRESSION", sample)
            previous = sample
        return PositionCheck(True, None, history[-1])

    def explain(self, media_id: str) -> dict:
        """Reconstruct a compact timeline for UI prompts and audits."""
        history = self._samples.get(media_id, [])
        return {
            "media_id": media_id,
            "sample_count": len(history),
            "regressions": sum(1 for sample in history if sample.kind == "regression"),
            "seeks": sum(1 for sample in history if sample.kind == "seek"),
            "earliest_ms": history[0].position_ms if history else None,
            "latest_ms": history[-1].position_ms if history else None,
            "captured_wall_range": (
                [history[0].wall, history[-1].wall] if history else None
            ),
        }

