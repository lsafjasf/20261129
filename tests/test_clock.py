import tempfile
import unittest

from offlineplay.clock import (
    ClockController,
    SimulatedClock,
    TrustedInterval,
)
from offlineplay.evidence import EvidenceLog
from offlineplay.keystore import KeyStore


class ClockTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.keystore = KeyStore(self.tmp.name, "dev-1")
        self.log = EvidenceLog(self.tmp.name, self.keystore)
        self.source = SimulatedClock(wall=1_000_000.0)
        self.clock = ClockController(self.log, self.source)

    def tearDown(self):
        self.tmp.cleanup()

    def test_monotonic_accumulates_across_samples(self):
        self.source.advance(10)
        first = self.clock.sample_reading()
        self.source.advance(7)
        second = self.clock.sample_reading()
        self.assertEqual(second.monotonic - first.monotonic, 7)
        self.assertEqual(second.wall, 1_000_017.0)

    def test_wall_rollback_is_recorded_not_trusted(self):
        self.source.advance(100)
        self.clock.sample_reading()
        self.source.reset_wall(500_000.0)
        reading = self.clock.sample_reading()
        self.assertEqual(reading.wall, 500_000.0)
        self.assertEqual(self.clock.rollback_count, 1)
        rollback_events = list(self.log.replay("clock_rollback"))
        self.assertEqual(len(rollback_events), 1)
        self.assertEqual(rollback_events[0].payload["previous_wall"], 1_000_100.0)

    def test_unanchored_interval_is_unbounded(self):
        self.source.advance(30)
        self.clock.sample_reading()
        interval = self.clock.trusted_interval()
        self.assertFalse(interval.anchored)
        self.assertFalse(interval.bounded)
        self.assertIsNone(interval.low)
        self.assertIsNone(interval.high)

    def test_anchor_plus_elapsed_gives_bounded_interval(self):
        self.source.advance(10)
        reading = self.clock.sample_reading()
        self.clock.add_anchor(1_000_009.0, 1_000_012.0, "ntp", reading.record_seq)
        self.source.advance(50)
        self.clock.sample_reading()
        interval = self.clock.trusted_interval()
        self.assertTrue(interval.anchored)
        self.assertAlmostEqual(interval.low, 1_000_059.0)
        self.assertLessEqual(interval.high, 1_000_065.0)

    def test_rollback_after_anchor_keeps_interval_bounded_via_monotonic(self):
        reading = self.clock.sample_reading()
        self.clock.add_anchor(1_000_000.0, 1_000_002.0, "ntp", reading.record_seq)
        self.source.advance(120)
        self.clock.sample_reading()
        self.source.reset_wall(100.0)
        self.clock.sample_reading()
        interval = self.clock.trusted_interval()
        self.assertTrue(interval.anchored)
        self.assertGreaterEqual(interval.low, 1_000_120.0)
        # RTC reset must not pull the upper bound down to 100s.
        self.assertGreater(interval.high, 1_000_100.0)
        self.assertEqual(interval.rollback_count, 1)

    def test_state_reconstructs_after_reload(self):
        self.source.advance(15)
        self.clock.sample_reading()
        self.source.reset_wall(42.0)
        self.clock.sample_reading()
        reloaded_log = EvidenceLog(self.tmp.name, KeyStore(self.tmp.name, "dev-1"))
        reloaded = ClockController(reloaded_log, self.source)
        self.assertEqual(reloaded.rollback_count, 1)
        self.assertEqual(reloaded.monotonic, self.clock.monotonic)

    def test_interval_contains_helper(self):
        interval = TrustedInterval(low=10.0, high=20.0, bounded=True,
                                   anchored=True, rollback_count=0)
        self.assertTrue(interval.contains(15.0))
        self.assertFalse(interval.contains(21.0))
        self.assertTrue(interval.definitely_after(5.0))
        self.assertTrue(interval.definitely_before(25.0))


if __name__ == "__main__":
    unittest.main()

