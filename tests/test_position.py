import tempfile
import unittest

from offlineplay.clock import SimulatedClock, ClockController
from offlineplay.evidence import EvidenceLog
from offlineplay.keystore import KeyStore
from offlineplay.position import PositionService


class PositionTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.keystore = KeyStore(self.tmp.name, "dev-1")
        self.log = EvidenceLog(self.tmp.name, self.keystore)
        self.source = SimulatedClock(wall=5_000.0)
        self.clock = ClockController(self.log, self.source)
        self.service = PositionService(self.log)

    def tearDown(self):
        self.tmp.cleanup()

    def _sample(self, position, duration=10_000, token=None):
        reading = self.clock.sample_reading()
        self.source.advance(5)
        return self.service.record_sample("m1", position, duration, reading, token)

    def test_progression_chain_is_consistent(self):
        self._sample(100)
        self._sample(250)
        self._sample(900)
        check = self.service.verify_chain("m1")
        self.assertTrue(check.consistent)
        self.assertEqual(check.latest.position_ms, 900)

    def test_seek_with_token_is_allowed(self):
        self._sample(1_000)
        self._sample(200, token="user-seek-7")
        check = self.service.verify_chain("m1")
        self.assertTrue(check.consistent)
        kinds = [sample.kind for sample in self.service.samples_for("m1")]
        self.assertEqual(kinds, ["progress", "seek"])

    def test_unexplained_regression_is_flagged(self):
        self._sample(1_000)
        self._sample(200)
        check = self.service.verify_chain("m1")
        self.assertFalse(check.consistent)
        self.assertEqual(check.reason, "POSITION_UNEXPLAINED_REGRESSION")

    def test_duration_change_breaks_consistency(self):
        self._sample(100, duration=10_000)
        self._sample(200, duration=9_000)
        check = self.service.verify_chain("m1")
        self.assertFalse(check.consistent)
        self.assertEqual(check.reason, "POSITION_DURATION_MISMATCH")

    def test_position_beyond_duration_rejected(self):
        reading = self.clock.sample_reading()
        with self.assertRaises(Exception):
            self.service.record_sample("m1", 10_001, 10_000, reading)

    def test_reload_preserves_chain(self):
        self._sample(100)
        self._sample(300)
        reloaded_log = EvidenceLog(self.tmp.name, KeyStore(self.tmp.name, "dev-1"))
        reloaded = PositionService(reloaded_log)
        self.assertTrue(reloaded.verify_chain("m1").consistent)
        self.assertEqual(reloaded.latest_for("m1").position_ms, 300)


if __name__ == "__main__":
    unittest.main()

