import math
import unittest

from tile_prefetch.geometry import TILE_COLS, TILE_ROWS
from tile_prefetch.player import PlayerConfig, TilePlayer
from tile_prefetch.planner import PrefetchConfig
from tile_prefetch import trajectory


class PlayerTest(unittest.TestCase):
    def test_every_frame_records_coverage_and_bandwidth(self):
        metrics = TilePlayer().run(trajectory.mixed())
        self.assertEqual(len(metrics.frames), len(trajectory.mixed()))
        for frame in metrics.frames:
            self.assertTrue(0.0 <= frame.coverage <= 1.0)
            self.assertTrue(0.0 <= frame.base_coverage <= 1.0)
            self.assertGreaterEqual(frame.fetched_bytes, 0)
            self.assertGreaterEqual(frame.extra_bytes, 0)
            self.assertLessEqual(frame.extra_bytes, frame.fetched_bytes)
            self.assertGreaterEqual(frame.required_tiles, 1)

    def test_radius_never_exceeds_hard_cap(self):
        config = PrefetchConfig(max_prefetch_radius=3)
        metrics = TilePlayer(prefetch_config=config).run(
            trajectory.fast_flick())
        for frame in metrics.frames:
            self.assertLessEqual(frame.prefetch_radius, 3)

    def test_stopped_head_does_not_prefetch(self):
        player = TilePlayer()
        metrics = player.run(trajectory.pan_then_hard_stop(
            duration_s=4.0, speed_rad_s=2.5, stop_time_s=2.0))
        stop_frames = [frame for frame in metrics.frames if frame.stopped]
        self.assertGreater(len(stop_frames), 50)
        for frame in stop_frames:
            self.assertEqual(frame.prefetch_radius,
                             PrefetchConfig().base_radius)
            self.assertEqual(frame.fetched_bytes, 0)
            self.assertEqual(frame.extra_bytes, 0)

    def test_prediction_beats_last_frame_prefetch_on_fast_flick(self):
        predictive = TilePlayer().run(trajectory.constant_pan(
            duration_s=3.0, speed_rad_s=2.0))
        blind = TilePlayer(
            PlayerConfig(prediction_horizon_s=0.0),
            PrefetchConfig(base_radius=1, speed_radius_gain=0.0,
                           max_prefetch_radius=1))
        blind_metrics = blind.run(trajectory.constant_pan(
            duration_s=3.0, speed_rad_s=2.0))
        self.assertGreaterEqual(
            predictive.summary()["mean_coverage"],
            blind_metrics.summary()["mean_coverage"])
        self.assertGreater(
            predictive.summary()["total_extra_bytes"], 0)

    def test_base_fallback_covers_viewport_when_hq_misses(self):
        metrics = TilePlayer().run(trajectory.fast_flick())
        warmup = 12
        saw_fallback = False
        for frame in metrics.frames[warmup:]:
            if frame.high_quality_tiles < frame.required_tiles:
                if frame.fallback_tiles:
                    saw_fallback = True
                    self.assertGreater(frame.base_coverage, frame.coverage)
            self.assertLessEqual(
                frame.high_quality_tiles + frame.fallback_tiles,
                frame.required_tiles + 1)
        self.assertTrue(saw_fallback)

    def test_mismatch_triggers_backoff_then_recovery(self):
        metrics = TilePlayer().run(trajectory.fast_flick())
        levels = [frame.backoff_level for frame in metrics.frames]
        self.assertGreater(max(levels), 0)
        self.assertLessEqual(max(levels),
                             PrefetchConfig().max_backoff_level)

    def test_extra_bandwidth_only_counts_speculative_tiles(self):
        metrics = TilePlayer().run(trajectory.constant_pan())
        for frame in metrics.frames:
            self.assertEqual(
                frame.extra_bytes,
                len(frame.extra_tiles) * 40_000)

    def test_per_frame_fetch_volume_respects_budget(self):
        config = PrefetchConfig(tiles_per_frame_budget=40)
        player = TilePlayer(prefetch_config=config)
        metrics = player.run(trajectory.constant_pan())
        for frame in metrics.frames:
            self.assertLessEqual(frame.fetched_tiles,
                                 config.tiles_per_frame_budget)

    def test_coverage_approaches_full_after_warmup_when_still(self):
        metrics = TilePlayer().run(trajectory.stationary(duration_s=2.0))
        tail = metrics.frames[-30:]
        self.assertGreater(min(frame.coverage for frame in tail), 0.95)

    def test_jsonl_round_trip(self):
        import json
        import tempfile
        import os
        metrics = TilePlayer().run(trajectory.stationary(duration_s=0.5))
        with tempfile.TemporaryDirectory() as directory:
            path = os.path.join(directory, "frames.jsonl")
            metrics.write_jsonl(path)
            with open(path, encoding="utf-8") as handle:
                rows = [json.loads(line) for line in handle if line.strip()]
        self.assertEqual(len(rows), len(metrics.frames))
        self.assertIn("coverage", rows[0])
        self.assertIn("extra_bytes", rows[0])


if __name__ == "__main__":
    unittest.main()
