import math
import unittest

from tile_prefetch.geometry import angle_diff, wrap_pi
from tile_prefetch.orientation import OrientationTracker


def feed(tracker, points, interval=1.0 / 60.0):
    for index, (yaw, pitch) in enumerate(points):
        tracker.update(index * interval, yaw, pitch)


class OrientationTest(unittest.TestCase):
    def test_constant_velocity_is_estimated(self):
        tracker = OrientationTracker()
        interval = 1.0 / 60.0
        points = [(2.0 * index * interval, 0.0) for index in range(30)]
        feed(tracker, points, interval)
        self.assertAlmostEqual(tracker.speed, 2.0, delta=0.3)
        prediction = tracker.predict(0.2)
        self.assertGreater(prediction.yaw, points[-1][0])

    def test_hard_stop_latches_zero_velocity(self):
        tracker = OrientationTracker()
        interval = 1.0 / 60.0
        points = [(2.0 * index * interval, 0.0) for index in range(60)]
        points += [(points[-1][0], 0.0) for _ in range(12)]
        feed(tracker, points, interval)
        self.assertTrue(tracker.stopped)
        self.assertEqual(tracker.speed, 0.0)
        prediction = tracker.predict(0.3)
        self.assertEqual(prediction.horizon_used_s, 0.0)
        self.assertAlmostEqual(prediction.yaw, points[-1][0])

    def test_prediction_leads_motion_during_pan(self):
        tracker = OrientationTracker()
        interval = 1.0 / 60.0
        points = [(1.5 * index * interval, 0.0) for index in range(40)]
        feed(tracker, points, interval)
        prediction = tracker.predict(0.25)
        self.assertGreater(angle_diff(prediction.yaw, points[-1][0]), 0.0)
        self.assertLessEqual(prediction.horizon_used_s,
                             tracker.max_prediction_horizon_s)

    def test_horizon_is_hard_capped(self):
        tracker = OrientationTracker(max_prediction_horizon_s=0.4)
        interval = 1.0 / 60.0
        points = [(3.0 * index * interval, 0.0) for index in range(40)]
        feed(tracker, points, interval)
        prediction = tracker.predict(5.0)
        self.assertLessEqual(prediction.horizon_used_s, 0.4)

    def test_wraparound_does_not_invent_spin(self):
        tracker = OrientationTracker()
        interval = 1.0 / 60.0
        start = math.pi - 0.2
        points = [(wrap_pi(start + 0.5 * index * interval), 0.0)
                  for index in range(20)]
        feed(tracker, points, interval)
        self.assertLess(abs(tracker._yaw_velocity), 2.0)
        self.assertAlmostEqual(tracker._yaw_velocity, 0.5, delta=0.3)

    def test_resume_after_stop_releases_latch(self):
        tracker = OrientationTracker()
        interval = 1.0 / 60.0
        points = [(2.0 * index * interval, 0.0) for index in range(40)]
        points += [(points[-1][0], 0.0) for _ in range(12)]
        feed(tracker, points, interval)
        self.assertTrue(tracker.stopped)
        for offset in range(1, 10):
            tracker.update((len(points) + offset) * interval,
                           points[-1][0] + 0.05 * offset, 0.0)
        self.assertFalse(tracker.stopped)
        self.assertGreater(tracker.speed, 0.5)


if __name__ == "__main__":
    unittest.main()
