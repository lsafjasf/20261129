"""End-to-end scenario: factory clock reset vs. offline license & last position.

Run with::

    python3 demo.py

The script uses a fresh temporary state directory and a deterministic simulated
clock. It walks through normal playback, a factory RTC reset, re-anchoring,
expiry uncertainty, revocation and storage tampering, printing the decision
engine's verdict at each step.
"""

from __future__ import annotations

import json
import os
import tempfile

from offlineplay import OfflineDevice, SimulatedClock
from offlineplay.policy import ACTION_READ_ONLY, ACTION_RESUME


def show(title: str, verdict) -> None:
    line = f"[{title}] action={verdict.action} reason={verdict.reason}"
    if verdict.can_resume and verdict.resume_position_ms is not None:
        line += f" resume_at_ms={verdict.resume_position_ms}"
    if verdict.warnings:
        line += f" warnings={list(verdict.warnings)}"
    print(line)
    print(f"    prompt: {verdict.message}")


def main() -> None:
    state_dir = tempfile.mkdtemp(prefix="offlineplay-demo-")
    print(f"state directory: {state_dir}\n")

    clock = SimulatedClock(wall=1_000_000.0)
    device = OfflineDevice(state_dir, "device-A1", clock)

    print("== 1. Online bootstrap: trusted anchor, license epoch, playback ==")
    device.anchor_trusted_time(999_998.0, 1_000_002.0, "ntp")
    device.licenses.grant(
        "epoch-1", ["movie-x"], start_at=900_000.0, end_at=2_000_000.0,
        issued_by="license-server",
    )
    device.record_playback("movie-x", position_ms=12_500, duration_ms=120_000)
    show("normal", device.decide("movie-x"))

    print("\n== 2. Factory reset: RTC jumps back, monotonic evidence survives ==")
    clock.advance(900)
    clock.reset_wall(42.0)
    show("after RTC reset, before re-anchor", device.decide("movie-x"))

    print("\n== 3. Re-anchor over any available channel (NTP/server claim) ==")
    device.anchor_trusted_time(1_000_900.0, 1_000_904.0, "ntp")
    show("re-anchored", device.decide("movie-x"))

    print("\n== 4. Wide trusted interval straddling license expiry ==")
    clock.advance(900_000)
    device.anchor_trusted_time(1_999_990.0, 2_000_020.0, "ntp")
    show("expiry uncertain", device.decide("movie-x"))

    print("\n== 5. Confirmed expiry after a precise anchor ==")
    clock.advance(2_000)
    device.anchor_trusted_time(2_000_010.0, 2_000_012.0, "ntp")
    show("expired", device.decide("movie-x"))

    print("\n== 6. Revocation delivered on next sync takes effect offline ==")
    device.licenses.revoke("epoch-1", reason="refund issued", issued_by="license-server")
    show("revoked", device.decide("movie-x"))

    print("\n== 7. Tampered local storage forces read-only protection ==")
    log_path = os.path.join(state_dir, "evidence.log")
    with open(log_path, "r", encoding="utf-8") as handle:
        lines = handle.readlines()
    envelope = json.loads(lines[2])
    envelope["payload"]["tampered"] = True
    lines[2] = json.dumps(envelope, sort_keys=True) + "\n"
    with open(log_path, "w", encoding="utf-8") as handle:
        handle.writelines(lines)
    reopened = OfflineDevice(state_dir, "device-A1", clock)
    show("tampered", reopened.decide("movie-x"))

    print("\n== Evidence inventory ==")
    types: dict[str, int] = {}
    for record in reopened.evidence.records():
        types[record.event_type] = types.get(record.event_type, 0) + 1
    print(json.dumps(types, indent=2, sort_keys=True))
    print(f"integrity issues: {len(reopened.evidence.issues)}")


if __name__ == "__main__":
    main()

