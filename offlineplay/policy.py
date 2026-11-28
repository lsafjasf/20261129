"""Resume / read-only decision engine.

The engine cross-checks three independently reconstructed evidence views:

1. clock evidence (trusted interval, rollback flags, storage tamper issues);
2. revocable license epoch state;
3. media sample-position chain.

Resume is allowed only when *all* views positively prove safety. Any missing
anchor, provable expiry, revocation, chain break, unexplained regression,
media/license mismatch or tamper issue degrades the device to a read-only
prompt with a stable machine-readable reason and a human-readable message.
"""

from __future__ import annotations

from dataclasses import dataclass, field

from .clock import ClockController, TrustedInterval
from .license import LicenseService, LicenseEpoch
from .position import PositionSample

ACTION_RESUME = "resume"
ACTION_READ_ONLY = "read_only"

REASON_OK = "OK"
REASON_TAMPER = "TAMPER_DETECTED"
REASON_NO_ANCHOR = "CLOCK_NO_TRUSTED_ANCHOR"
REASON_NO_LICENSE = "NO_ACTIVE_LICENSE"
REASON_LICENSE_TIME = "LICENSE_TIME_UNCERTAIN"
REASON_LICENSE_EXPIRED = "LICENSE_EXPIRED"
REASON_LICENSE_EARLY = "LICENSE_NOT_YET_VALID"
REASON_NO_SAMPLES = "NO_PLAYBACK_EVIDENCE"
REASON_CHAIN_BROKEN = "POSITION_CHAIN_BROKEN"
REASON_DURATION_MISMATCH = "POSITION_DURATION_MISMATCH"
REASON_REGRESSION = "POSITION_UNEXPLAINED_REGRESSION"
REASON_POSITION_TIME = "POSITION_OUTSIDE_TRUSTED_TIME"
REASON_MEDIA_NOT_LICENSED = "MEDIA_NOT_IN_LICENSE_SCOPE"
REASON_EPOCH_SUPERSEDED = "POSITION_EPOCH_SUPERSEDED"


@dataclass(frozen=True)
class Verdict:
    action: str
    reason: str
    message: str
    media_id: str
    resume_position_ms: int | None = None
    trusted: TrustedInterval | None = None
    epoch: LicenseEpoch | None = None
    sample: PositionSample | None = None
    warnings: tuple[str, ...] = field(default_factory=tuple)

    @property
    def can_resume(self) -> bool:
        return self.action == ACTION_RESUME


_MESSAGES = {
    REASON_TAMPER: "本地证据完整性校验失败，已进入只读保护模式，请重新联网核验。",
    REASON_NO_ANCHOR: "缺少可信时钟锚点，无法确认许可时效，暂以只读模式展示。",
    REASON_NO_LICENSE: "该内容没有有效离线许可，仅可只读查看。",
    REASON_LICENSE_TIME: "可信时间区间无法落入许可有效期，时间不确定，已暂停续播。",
    REASON_LICENSE_EXPIRED: "许可已确认过期，仅可只读查看。",
    REASON_LICENSE_EARLY: "许可尚未到生效时间，仅可只读查看。",
    REASON_NO_SAMPLES: "没有可核验的历史播放位置，将从头开始（只读提示）。",
    REASON_CHAIN_BROKEN: "播放位置证据链断裂，存在篡改风险，已进入只读模式。",
    REASON_DURATION_MISMATCH: "媒体时长与采样证据不一致，无法安全定位，已进入只读模式。",
    REASON_REGRESSION: "检测到无法解释的播放位置回退，已暂停续播并进入只读模式。",
    REASON_POSITION_TIME: "最后播放位置的采集时间与可信时钟矛盾，已进入只读模式。",
    REASON_MEDIA_NOT_LICENSED: "当前许可不覆盖该媒体，仅可只读查看。",
    REASON_EPOCH_SUPERSEDED: "记录播放位置的许可 epoch 已被取代，需重新授权后续播。",
}


class PolicyEngine:
    def __init__(
        self,
        clock: ClockController,
        licenses: LicenseService,
        positions,
        evidence_log,
    ):
        self._clock = clock
        self._licenses = licenses
        self._positions = positions
        self._log = evidence_log

    def evaluate(self, media_id: str) -> Verdict:
        warnings: list[str] = []

        # 1) Evidence storage integrity is the precondition for everything.
        if self._log.tainted:
            codes = sorted({issue.code for issue in self._log.issues})
            return self._deny(
                REASON_TAMPER,
                media_id,
                warnings=tuple(warnings + [f"evidence_issues={','.join(codes)}"]),
            )

        # 2) Clock evidence: reconstruct trusted time without trusting the RTC.
        trusted = self._clock.trusted_interval()
        if trusted.rollback_count:
            warnings.append(f"wall_clock_rollbacks={trusted.rollback_count}")
        if not trusted.anchored:
            return self._deny(REASON_NO_ANCHOR, media_id, trusted, warnings)

        # 3) License epoch evidence against the whole trusted interval.
        license_verdict = self._licenses.evaluate(media_id, trusted)
        if not license_verdict.usable:
            reason_map = {
                "NO_ACTIVE_LICENSE": REASON_NO_LICENSE,
                "LICENSE_TIME_UNCERTAIN": REASON_LICENSE_TIME,
                "LICENSE_EXPIRED": REASON_LICENSE_EXPIRED,
                "LICENSE_NOT_YET_VALID": REASON_LICENSE_EARLY,
            }
            return self._deny(
                reason_map[license_verdict.reason],
                media_id,
                trusted,
                license_verdict.epoch,
                warnings,
            )
        epoch = license_verdict.epoch
        assert epoch is not None

        # 4) Position evidence: existence first, then chain integrity.
        sample = self._positions.latest_for(media_id)
        if sample is None:
            return self._deny(
                REASON_NO_SAMPLES, media_id, trusted, epoch, warnings
            )
        chain = self._positions.verify_chain(media_id)
        if not chain.consistent:
            reason_map = {
                "POSITION_CHAIN_BROKEN": REASON_CHAIN_BROKEN,
                "POSITION_DURATION_MISMATCH": REASON_DURATION_MISMATCH,
                "POSITION_UNEXPLAINED_REGRESSION": REASON_REGRESSION,
            }
            return self._deny(
                reason_map[chain.reason],
                media_id,
                trusted,
                epoch,
                warnings,
                sample=chain.latest,
            )

        # 5) Cross-view contradictions.
        if not epoch.covers_media(media_id):
            return self._deny(
                REASON_MEDIA_NOT_LICENSED, media_id, trusted, epoch, warnings, sample
            )
        if epoch.superseded_by is not None:
            return self._deny(
                REASON_EPOCH_SUPERSEDED, media_id, trusted, epoch, warnings, sample
            )
        if not self._sample_time_plausible(sample, trusted):
            return self._deny(
                REASON_POSITION_TIME, media_id, trusted, epoch, warnings, sample
            )

        return Verdict(
            action=ACTION_RESUME,
            reason=REASON_OK,
            message=(
                f"可从 {sample.position_ms} ms 处安全续播；许可 epoch "
                f"{epoch.epoch_id} 在可信时间区间内有效。"
            ),
            media_id=media_id,
            resume_position_ms=sample.position_ms,
            trusted=trusted,
            epoch=epoch,
            sample=sample,
            warnings=tuple(warnings),
        )

    @staticmethod
    def _sample_time_plausible(sample: PositionSample, trusted: TrustedInterval) -> bool:
        # The RTC is untrusted after a factory reset, so wall readings can
        # never order events. The sample carries the device monotonic
        # accumulator at capture time; TrustedInterval anchors carry theirs.
        # A sample stamped *after* the anchor's monotonic point cannot have a
        # wall reading below the anchor's trusted lower bound: that is the
        # rollback contradiction. Same-boot/same-point ordering is permitted.
        anchor_mono = getattr(trusted, "anchor_monotonic", None)
        if anchor_mono is None:
            return True
        if sample.monotonic <= anchor_mono:
            return True
        if trusted.low is not None and sample.wall + 60 < trusted.low:
            return False
        return True

    def _deny(
        self,
        reason: str,
        media_id: str,
        trusted: TrustedInterval | None = None,
        epoch: LicenseEpoch | None = None,
        warnings: list[str] | None = None,
        sample: PositionSample | None = None,
    ) -> Verdict:
        return Verdict(
            action=ACTION_READ_ONLY,
            reason=reason,
            message=_MESSAGES[reason],
            media_id=media_id,
            resume_position_ms=None,
            trusted=trusted,
            epoch=epoch,
            sample=sample,
            warnings=tuple(warnings or ()),
        )

