"""Revocable offline license epochs.

Licenses are never stored as a single mutable blob. Each license lifecycle
transition is an evidence record; replaying them reconstructs every epoch.
A revocation record immediately retires an epoch, so previously signed offline
playback rights become unconditionally read-only even while the device stays
offline. Supersession (a new grant replaces an old one) is recorded but never
silently deletes prior evidence.
"""

from __future__ import annotations

from dataclasses import dataclass, field

from .evidence import EvidenceLog, Record
from .errors import LicenseError

EVENT_GRANT = "license_grant"
EVENT_EXTEND = "license_extend"
EVENT_REVOKE = "license_revoke"
EVENT_SUPERSEDE = "license_supersede"

STATUS_ACTIVE = "active"
STATUS_EXPIRED = "expired"
STATUS_REVOKED = "revoked"


@dataclass
class LicenseEpoch:
    epoch_id: str
    media_ids: frozenset[str]
    start_at: float
    end_at: float
    granted_seq: int
    extended_seq: int
    revoked: bool = False
    revoked_seq: int | None = None
    revoke_reason: str | None = None
    superseded_by: str | None = None
    history: list[dict] = field(default_factory=list)

    @property
    def status(self) -> str:
        if self.revoked:
            return STATUS_REVOKED
        return STATUS_ACTIVE

    def covers_media(self, media_id: str) -> bool:
        return media_id in self.media_ids


@dataclass(frozen=True)
class LicenseVerdict:
    usable: bool
    reason: str
    epoch: LicenseEpoch | None


class LicenseService:
    def __init__(self, log: EvidenceLog):
        self._log = log
        self._epochs: dict[str, LicenseEpoch] = {}
        self._replay()

    def _replay(self) -> None:
        for record in self._log.replay():
            payload = record.payload
            if record.event_type == EVENT_GRANT:
                epoch = LicenseEpoch(
                    epoch_id=payload["epoch_id"],
                    media_ids=frozenset(payload["media_ids"]),
                    start_at=float(payload["start_at"]),
                    end_at=float(payload["end_at"]),
                    granted_seq=record.seq,
                    extended_seq=record.seq,
                    history=[{"seq": record.seq, "event": EVENT_GRANT, "payload": payload}],
                )
                self._epochs[epoch.epoch_id] = epoch
            elif record.event_type == EVENT_EXTEND:
                epoch = self._require(payload["epoch_id"], record.seq)
                new_end = float(payload["new_end_at"])
                if new_end < epoch.end_at:
                    raise LicenseError(
                        f"extend at seq {record.seq} shortens epoch {epoch.epoch_id}"
                    )
                epoch.end_at = new_end
                epoch.extended_seq = record.seq
                epoch.history.append({"seq": record.seq, "event": EVENT_EXTEND, "payload": payload})
            elif record.event_type == EVENT_REVOKE:
                epoch = self._require(payload["epoch_id"], record.seq)
                epoch.revoked = True
                epoch.revoked_seq = record.seq
                epoch.revoke_reason = payload.get("reason")
                epoch.history.append({"seq": record.seq, "event": EVENT_REVOKE, "payload": payload})
            elif record.event_type == EVENT_SUPERSEDE:
                epoch = self._require(payload["epoch_id"], record.seq)
                epoch.superseded_by = payload["successor_epoch_id"]
                epoch.history.append(
                    {"seq": record.seq, "event": EVENT_SUPERSEDE, "payload": payload}
                )

    def _require(self, epoch_id: str, seq: int) -> LicenseEpoch:
        epoch = self._epochs.get(epoch_id)
        if epoch is None:
            raise LicenseError(f"event at seq {seq} references unknown epoch {epoch_id}")
        return epoch

    # ------------------------------------------------------------- mutations
    def grant(
        self,
        epoch_id: str,
        media_ids: list[str] | frozenset[str],
        start_at: float,
        end_at: float,
        issued_by: str,
        replaces_epoch: str | None = None,
    ) -> Record:
        if end_at <= start_at:
            raise LicenseError("license end must be after start")
        if epoch_id in self._epochs:
            raise LicenseError(f"epoch {epoch_id} already exists")
        record = self._log.append(
            EVENT_GRANT,
            {
                "epoch_id": epoch_id,
                "media_ids": sorted(media_ids),
                "start_at": start_at,
                "end_at": end_at,
                "issued_by": issued_by,
                "replaces_epoch": replaces_epoch,
            },
        )
        self._replay()
        if replaces_epoch is not None:
            self.supersede(replaces_epoch, epoch_id)
        return record

    def extend(self, epoch_id: str, new_end_at: float, issued_by: str) -> Record:
        record = self._log.append(
            EVENT_EXTEND,
            {"epoch_id": epoch_id, "new_end_at": new_end_at, "issued_by": issued_by},
        )
        self._replay()
        return record

    def revoke(self, epoch_id: str, reason: str, issued_by: str) -> Record:
        if epoch_id not in self._epochs:
            raise LicenseError(f"unknown epoch {epoch_id}")
        record = self._log.append(
            EVENT_REVOKE,
            {"epoch_id": epoch_id, "reason": reason, "issued_by": issued_by},
        )
        self._replay()
        return record

    def supersede(self, epoch_id: str, successor_epoch_id: str) -> Record:
        record = self._log.append(
            EVENT_SUPERSEDE,
            {"epoch_id": epoch_id, "successor_epoch_id": successor_epoch_id},
        )
        self._replay()
        return record

    # -------------------------------------------------------------- queries
    def epochs(self) -> tuple[LicenseEpoch, ...]:
        return tuple(self._epochs.values())

    def get(self, epoch_id: str) -> LicenseEpoch:
        return self._require(epoch_id, -1)

    def active_epochs_for(self, media_id: str) -> tuple[LicenseEpoch, ...]:
        return tuple(
            epoch
            for epoch in self._epochs.values()
            if not epoch.revoked and epoch.covers_media(media_id)
        )

    def evaluate(self, media_id: str, trusted) -> LicenseVerdict:
        """Decide license usability against a :class:`TrustedInterval`.

        The whole trusted interval must fit inside the licensed window: any
        possibility that the license has not started or has expired yields a
        non-usable verdict rather than a guess.
        """
        candidates = self.active_epochs_for(media_id)
        if not candidates:
            return LicenseVerdict(False, "NO_ACTIVE_LICENSE", None)
        best: LicenseEpoch | None = None
        for epoch in candidates:
            if trusted.low is not None and trusted.low < epoch.start_at:
                continue
            if trusted.high is not None and trusted.high > epoch.end_at:
                continue
            if best is None or epoch.end_at > best.end_at:
                best = epoch
        if best is not None:
            return LicenseVerdict(True, "OK", best)
        # Distinguish uncertainty from a provable expiry/early-start.
        for epoch in candidates:
            if trusted.definitely_before(epoch.start_at):
                return LicenseVerdict(False, "LICENSE_NOT_YET_VALID", epoch)
            if trusted.definitely_after(epoch.end_at):
                return LicenseVerdict(False, "LICENSE_EXPIRED", epoch)
        return LicenseVerdict(False, "LICENSE_TIME_UNCERTAIN", candidates[0])

