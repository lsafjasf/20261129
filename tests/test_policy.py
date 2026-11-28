import json
import os
import tempfile
import unittest

from offlineplay import OfflineDevice, SimulatedClock
from offlineplay.policy import (
    ACTION_READ_ONLY,
    ACTION_RESUME,
    REASON_EPOCH_SUPERSEDED,
    REASON_LICENSE_EXPIRED,
    REASON_LICENSE_TIME,
    REASON_NO_ANCHOR,
    REASON_NO_SAMPLES,
    REASON_POSITION_TIME,
    REASON_REGRESSION,
    REASON_TAMPER,
)


class PolicyIntegrationTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = self.tmp.name
        self.source = SimulatedClock(wall=1_000_000.0)
        self.device = OfflineDevice(self.dir, "dev-1", self.source)

    def tearDown(self):
        self.tmp.cleanup()

    def _bootstrap(self, end_at=2_000_000.0):
        self.device.anchor_trusted_time(999_998.0, 1_000_002.0, "ntp")
        self.device.licenses.grant("e1", ["m1"], 900_000.0, end_at, "server")
        self.device.record_playback("m1", 5_000, 60_000)

    def test_happy_path_resumes_at_last_position(self):
        self._bootstrap()
        self.source.advance(30)
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.action, ACTION_RESUME)
        self.assertEqual(verdict.resume_position_ms, 5_000)
        self.assertEqual(verdict.epoch.epoch_id, "e1")

    def test_factory_clock_reset_still_resumes_with_fresh_anchor(self):
        self._bootstrap()
        self.source.advance(120)
        self.device.anchor_trusted_time(1_000_120.0, 1_000_124.0, "ntp")
        self.source.reset_wall(100.0)
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.action, ACTION_RESUME)
        self.assertTrue(
            any("rollback" in warning for warning in verdict.warnings)
        )

    def test_storage_without_any_anchor_becomes_read_only(self):
        # A device whose anchor evidence was wiped by the reset but whose
        # license/position records survived cannot reconstruct trusted time.
        anchorless_dir = tempfile.TemporaryDirectory()
        self.addCleanup(anchorless_dir.cleanup)
        source = SimulatedClock(wall=1_000_000.0)
        device = OfflineDevice(anchorless_dir.name, "dev-2", source)
        reading = device.clock.sample_reading()
        device.licenses.grant("e1", ["m1"], 900_000.0, 2_000_000.0, "server")
        device.positions.record_sample("m1", 5_000, 60_000, reading)
        verdict = device.decide("m1")
        self.assertEqual(verdict.action, ACTION_READ_ONLY)
        self.assertEqual(verdict.reason, REASON_NO_ANCHOR)

    def test_provable_expiry_is_read_only(self):
        self._bootstrap(end_at=1_000_050.0)
        self.source.advance(120)
        self.device.anchor_trusted_time(1_000_120.0, 1_000_124.0, "ntp")
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.reason, REASON_LICENSE_EXPIRED)
        self.assertEqual(verdict.action, ACTION_READ_ONLY)

    def test_expiry_uncertainty_is_read_only(self):
        self._bootstrap(end_at=1_000_121.0)
        # Wide anchor interval straddles the expiry boundary.
        self.device.anchor_trusted_time(1_000_110.0, 1_000_130.0, "ntp")
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.reason, REASON_LICENSE_TIME)
        self.assertEqual(verdict.action, ACTION_READ_ONLY)

    def test_revoked_epoch_blocks_resume_offline(self):
        self._bootstrap()
        self.device.licenses.revoke("e1", "policy violation", "server")
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.action, ACTION_READ_ONLY)
        self.assertEqual(verdict.reason, "NO_ACTIVE_LICENSE")

    def test_superseded_epoch_requires_new_grant(self):
        self._bootstrap()
        self.device.licenses.supersede("e1", "e2")
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.reason, REASON_EPOCH_SUPERSEDED)
        self.assertEqual(verdict.action, ACTION_READ_ONLY)

    def test_no_playback_evidence_is_read_only_prompt(self):
        self.device.anchor_trusted_time(999_998.0, 1_000_002.0, "ntp")
        self.device.licenses.grant("e1", ["m9"], 900_000.0, 2_000_000.0, "server")
        verdict = self.device.decide("m9")
        self.assertEqual(verdict.reason, REASON_NO_SAMPLES)
        self.assertEqual(verdict.action, ACTION_READ_ONLY)

    def test_unexplained_position_regression_is_read_only(self):
        self._bootstrap()
        self.device.record_playback("m1", 1_000, 60_000)
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.reason, REASON_REGRESSION)

    def test_sample_wall_contradicts_trusted_time(self):
        # Sample is captured after the anchor in monotonic time, but an RTC
        # reset makes its wall reading precede the anchor's trusted low bound.
        self.device.anchor_trusted_time(999_998.0, 1_000_002.0, "ntp")
        self.device.licenses.grant("e1", ["m1"], 0.0, 9_999_999.0, "server")
        self.source.advance(5_000)
        self.source.reset_wall(500.0)
        reading = self.device.clock.sample_reading()
        self.device.positions.record_sample("m1", 5_000, 60_000, reading)
        verdict = self.device.decide("m1")
        self.assertEqual(verdict.reason, REASON_POSITION_TIME)
        self.assertEqual(verdict.action, ACTION_READ_ONLY)

    def test_tampered_storage_forces_read_only(self):
        self._bootstrap()
        log_path = os.path.join(self.dir, "evidence.log")
        with open(log_path, "r", encoding="utf-8") as handle:
            lines = handle.readlines()
        envelope = json.loads(lines[0])
        envelope["payload"]["tampered"] = True
        lines[0] = json.dumps(envelope, sort_keys=True) + "\n"
        with open(log_path, "w", encoding="utf-8") as handle:
            handle.writelines(lines)
        device = OfflineDevice(self.dir, "dev-1", self.source)
        verdict = device.decide("m1")
        self.assertEqual(verdict.reason, REASON_TAMPER)
        self.assertEqual(verdict.action, ACTION_READ_ONLY)

    def test_persistence_across_device_reload(self):
        self._bootstrap()
        self.source.advance(60)
        device = OfflineDevice(self.dir, "dev-1", self.source)
        device.anchor_trusted_time(1_000_060.0, 1_000_064.0, "ntp")
        verdict = device.decide("m1")
        self.assertEqual(verdict.action, ACTION_RESUME)
        self.assertEqual(verdict.resume_position_ms, 5_000)


if __name__ == "__main__":
    unittest.main()

