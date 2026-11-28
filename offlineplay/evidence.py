"""Append-only tamper-evident evidence log.

Every state transition (clock reading, trusted anchor, license epoch change,
playback sample) is stored as one record. Records form a SHA-256 hash chain and
are individually HMAC-signed, so deletion, insertion, reordering or editing is
detectable. A separately rewritten pin file records the verified high-water
mark; a mismatch between pin and log is itself evidence of tampering.

The log is the single source of truth: derived subsystems reconstruct their
state purely by replaying it, which makes every license/resume decision
auditable and reversible by adding compensating records (e.g. a revocation).
"""

from __future__ import annotations

import hashlib
import hmac
import json
import os
from dataclasses import dataclass
from typing import Any, Iterator

from .errors import TamperError
from .keystore import KeyStore

_LOG_FILE = "evidence.log"
_PIN_FILE = "evidence.pin"
_GENESIS_HASH = "0" * 64


def canonical_bytes(payload: dict[str, Any]) -> bytes:
    """Deterministic serialization used for hashing and signing."""
    return json.dumps(payload, sort_keys=True, separators=(",", ":")).encode("utf-8")


@dataclass(frozen=True)
class Record:
    seq: int
    prev_hash: str
    this_hash: str
    key_id: str
    signature: str
    event_type: str
    payload: dict[str, Any]

    def to_envelope(self) -> dict[str, Any]:
        return {
            "seq": self.seq,
            "prev_hash": self.prev_hash,
            "this_hash": self.this_hash,
            "key_id": self.key_id,
            "signature": self.signature,
            "event_type": self.event_type,
            "payload": self.payload,
        }

    @classmethod
    def from_envelope(cls, envelope: dict[str, Any]) -> "Record":
        return cls(
            seq=envelope["seq"],
            prev_hash=envelope["prev_hash"],
            this_hash=envelope["this_hash"],
            key_id=envelope["key_id"],
            signature=envelope["signature"],
            event_type=envelope["event_type"],
            payload=envelope["payload"],
        )

    def signed_body(self) -> bytes:
        return canonical_bytes(
            {
                "seq": self.seq,
                "prev_hash": self.prev_hash,
                "event_type": self.event_type,
                "payload": self.payload,
            }
        )


@dataclass(frozen=True)
class EvidenceIssue:
    seq: int | None
    code: str
    detail: str


class EvidenceLog:
    """Replayable, integrity-checked append-only log."""

    def __init__(self, state_dir: str, keystore: KeyStore):
        self._path = os.path.join(state_dir, _LOG_FILE)
        self._pin_path = os.path.join(state_dir, _PIN_FILE)
        self._keystore = keystore
        self._records: list[Record] = []
        self._issues: list[EvidenceIssue] = []
        self._load()

    # ------------------------------------------------------------------ load
    def _load(self) -> None:
        envelopes: list[dict[str, Any]] = []
        if os.path.exists(self._path):
            with open(self._path, "r", encoding="utf-8") as handle:
                for line_no, line in enumerate(handle, start=1):
                    line = line.strip()
                    if not line:
                        continue
                    try:
                        envelopes.append(json.loads(line))
                    except json.JSONDecodeError as exc:
                        self._issues.append(
                            EvidenceIssue(None, "malformed_line", f"line {line_no}: {exc}")
                        )
        self._records = [Record.from_envelope(env) for env in envelopes]
        self._verify_chain()
        self._verify_pin(len(envelopes))

    def _verify_chain(self) -> None:
        prev_hash = _GENESIS_HASH
        for index, record in enumerate(self._records):
            expected_seq = index + 1
            if record.seq != expected_seq:
                self._issues.append(
                    EvidenceIssue(record.seq, "bad_sequence", f"expected {expected_seq}")
                )
            if record.prev_hash != prev_hash:
                self._issues.append(
                    EvidenceIssue(record.seq, "chain_break", "prev_hash mismatch")
                )
            body = record.signed_body()
            chain_hash = hashlib.sha256(prev_hash.encode("ascii") + body).hexdigest()
            if not _const_eq(chain_hash, record.this_hash):
                self._issues.append(
                    EvidenceIssue(record.seq, "bad_hash", "record hash mismatch")
                )
            try:
                signature_ok = self._keystore.verify(
                    record.key_id, body, record.signature
                )
            except TamperError as exc:
                signature_ok = False
                self._issues.append(EvidenceIssue(record.seq, "unknown_key", str(exc)))
            if not signature_ok:
                self._issues.append(
                    EvidenceIssue(record.seq, "bad_signature", "HMAC verification failed")
                )
            prev_hash = record.this_hash

    def _verify_pin(self, envelope_count: int) -> None:
        if not os.path.exists(self._pin_path):
            if envelope_count:
                self._issues.append(
                    EvidenceIssue(None, "pin_missing", "high-water mark file absent")
                )
            return
        with open(self._pin_path, "r", encoding="utf-8") as handle:
            pin = json.load(handle)
        head = self._records[-1] if self._records else None
        if head is None or pin.get("seq") != head.seq or pin.get("hash") != head.this_hash:
            self._issues.append(
                EvidenceIssue(None, "pin_desync", "pin does not match log head")
            )

    # ----------------------------------------------------------------- append
    def append(self, event_type: str, payload: dict[str, Any]) -> Record:
        if self._issues:
            raise TamperError("evidence log is tainted; refusing to append")
        seq = len(self._records) + 1
        prev_hash = self._records[-1].this_hash if self._records else _GENESIS_HASH
        provisional = Record(
            seq=seq,
            prev_hash=prev_hash,
            this_hash="",
            key_id="",
            signature="",
            event_type=event_type,
            payload=payload,
        )
        body = provisional.signed_body()
        key_id, signature = self._keystore.sign(body)
        this_hash = hashlib.sha256(prev_hash.encode("ascii") + body).hexdigest()
        record = Record(
            seq=seq,
            prev_hash=prev_hash,
            this_hash=this_hash,
            key_id=key_id,
            signature=signature,
            event_type=event_type,
            payload=payload,
        )
        self._persist_record(record)
        self._records.append(record)
        self._write_pin(record)
        return record

    def _persist_record(self, record: Record) -> None:
        envelope = json.dumps(record.to_envelope(), sort_keys=True)
        with open(self._path, "a", encoding="utf-8") as handle:
            handle.write(envelope + "\n")
            handle.flush()
            os.fsync(handle.fileno())

    def _write_pin(self, record: Record) -> None:
        pin = {"seq": record.seq, "hash": record.this_hash}
        tmp_path = self._pin_path + ".tmp"
        with open(tmp_path, "w", encoding="utf-8") as handle:
            json.dump(pin, handle, sort_keys=True)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(tmp_path, self._pin_path)

    # ------------------------------------------------------------------ reads
    @property
    def issues(self) -> tuple[EvidenceIssue, ...]:
        return tuple(self._issues)

    @property
    def tainted(self) -> bool:
        return bool(self._issues)

    @property
    def head_seq(self) -> int:
        return len(self._records)

    def replay(self, event_type: str | None = None) -> Iterator[Record]:
        for record in self._records:
            if event_type is None or record.event_type == event_type:
                yield record

    def records(self) -> tuple[Record, ...]:
        return tuple(self._records)


def _const_eq(left: str, right: str) -> bool:
    return hmac.compare_digest(left, right)


def open_evidence_log(state_dir: str, device_id: str) -> tuple[KeyStore, EvidenceLog]:
    """Load keystore and log, surfacing integrity issues on the log object."""
    os.makedirs(state_dir, exist_ok=True)
    keystore = KeyStore(state_dir, device_id)
    log = EvidenceLog(state_dir, keystore)
    return keystore, log

