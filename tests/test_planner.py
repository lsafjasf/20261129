import math
import unittest

from tile_prefetch.geometry import ring_distance, tile_at
from tile_prefetch.orientation import Prediction
from tile_prefetch.planner import (
    MismatchController,
    PrefetchConfig,
    PrefetchPlanner,
)


def make_prediction(speed=0.0, stopped=False, yaw=0.0, pitch=0.0):
    return Prediction(
        yaw=yaw, pitch=pitch,
        yaw_velocity=speed, pitch_velocity=0.0,
        speed=speed, confidence=0.9 if speed > 0 else 0.0,
        horizon_used_s=0.0, stopped=stopped,
    )


REQUIRED = frozenset({(15, 8), (16, 8), (17, 8)})


class PlannerTest(unittest.TestCase):
    def test_radius_scales_with_speed_but_is_capped(self):
        planner = PrefetchPlanner(
            PrefetchConfig(base_radius=1, speed_radius_gain=1.6,
                           max_prefetch_radius=3))
        for speed, expected_max in [(0.5, 2), (2.0, 3), (50.0, 3)]:
            plan = planner.plan(
                0.0, 0.0, make_prediction(speed=speed),
                REQUIRED, 0.25)
            self.assertLessEqual(plan.radius, 3)
            center = tile_at(0.0, 0.0)
            for col, row in plan.candidates - REQUIRED:
                self.assertLessEqual(
                    ring_distance(col, row, center[0], center[1]),
                    expected_max)

    def test_stop_never_grows_radius_or_horizon(self):
        planner = PrefetchPlanner()
        plan = planner.plan(
            0.0, 0.0, make_prediction(speed=4.0, stopped=True),
            REQUIRED, 0.25)
        self.assertEqual(plan.radius, PrefetchConfig().base_radius)
        self.assertEqual(plan.horizon_s, 0.0)

    def test_required_tiles_always_included(self):
        planner = PrefetchPlanner()
        plan = planner.plan(
            0.0, 0.0, make_prediction(speed=1.0, yaw=2.5),
            REQUIRED, 0.25)
        self.assertTrue(REQUIRED.issubset(plan.candidates))

    def test_backoff_shrinks_radius_and_horizon(self):
        config = PrefetchConfig(mismatch_coverage_threshold=0.9,
                                warmup_frames=0,
                                base_gate_enabled=False)
        controller = MismatchController(config)
        self.assertEqual(controller.observe(0.2, 0.2, force=True), True)
        self.assertEqual(controller.backoff_level, 1)
        planner = PrefetchPlanner(config)
        planner.mismatch_controller = controller
        plan = planner.plan(
            0.0, 0.0, make_prediction(speed=2.0), REQUIRED, 0.25)
        self.assertEqual(plan.radius, 2)
        self.assertAlmostEqual(plan.horizon_s, 0.25 * 0.5)

    def test_backoff_recovers_after_healthy_streak(self):
        config = PrefetchConfig(recover_frames=3, warmup_frames=0)
        controller = MismatchController(config)
        controller.observe(0.1, 0.1, force=True)
        self.assertEqual(controller.backoff_level, 1)
        for _ in range(3):
            controller.observe(1.0, 1.0, force=True)
        self.assertEqual(controller.backoff_level, 0)

    def test_backoff_level_is_capped(self):
        config = PrefetchConfig(max_backoff_level=2, warmup_frames=0)
        controller = MismatchController(config)
        for _ in range(6):
            controller.observe(0.0, 0.0, force=True)
        self.assertEqual(controller.backoff_level, 2)

    def test_frame_budget_is_respected(self):
        config = PrefetchConfig(tiles_per_frame_budget=10)
        planner = PrefetchPlanner(config)
        plan = planner.plan(
            0.0, 0.0, make_prediction(speed=3.0), REQUIRED, 0.25)
        self.assertLessEqual(len(plan.candidates), 10)
        self.assertTrue(REQUIRED.issubset(plan.candidates))


if __name__ == "__main__":
    unittest.main()
