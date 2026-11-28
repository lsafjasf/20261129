import math
import unittest

from tile_prefetch.geometry import (
    TILE_COLS,
    TILE_ROWS,
    Viewport,
    angle_diff,
    great_circle_distance,
    ring_distance,
    tile_area_weight,
    tile_at,
    tile_center,
    tiles_within_radius,
    wrap_pi,
)


class GeometryTest(unittest.TestCase):
    def test_wrap_pi_keeps_canonical_range(self):
        self.assertEqual(wrap_pi(math.pi), math.pi)
        self.assertAlmostEqual(wrap_pi(3 * math.pi), math.pi)
        self.assertAlmostEqual(wrap_pi(-3 * math.pi), math.pi)
        self.assertAlmostEqual(wrap_pi(0.0), 0.0)

    def test_angle_diff_uses_shortest_path(self):
        self.assertAlmostEqual(angle_diff(math.pi - 0.1,
                                          -math.pi + 0.1), -0.2)
        self.assertAlmostEqual(angle_diff(-math.pi + 0.05,
                                          math.pi - 0.05), 0.1)

    def test_tile_at_round_trips_with_center(self):
        for col, row in [(0, 0), (31, 15), (16, 8), (5, 3)]:
            yaw, pitch = tile_center(col, row)
            self.assertEqual(tile_at(yaw, pitch), (col, row))

    def test_ring_distance_honours_seam_wrap(self):
        self.assertEqual(ring_distance(0, 8, 31, 8), 1)
        self.assertEqual(ring_distance(0, 0, 2, 3), 3)
        self.assertEqual(ring_distance(31, 15, 0, 15), 1)

    def test_radius_ring_sizes_and_bounds(self):
        ring_one = tiles_within_radius(16, 8, 1)
        self.assertEqual(len(ring_one), 9)
        ring_three = tiles_within_radius(16, 8, 3)
        self.assertEqual(len(ring_three), 49)
        for col, row in ring_three:
            self.assertTrue(0 <= col < TILE_COLS)
            self.assertTrue(0 <= row < TILE_ROWS)
        self.assertEqual(tiles_within_radius(16, 8, -1), [])

    def test_area_weight_peaks_at_equator(self):
        self.assertAlmostEqual(tile_area_weight(TILE_ROWS // 2 - 1),
                               math.cos(tile_center(0, 7)[1]), places=6)
        self.assertLess(tile_area_weight(0), tile_area_weight(8))

    def test_viewport_required_tiles_are_connected(self):
        viewport = Viewport(0.0, 0.0, math.radians(90), math.radians(90))
        tiles = viewport.required_tiles()
        self.assertGreater(len(tiles), 20)
        center_col, center_row = tile_at(0.0, 0.0)
        self.assertIn((center_col, center_row), tiles)
        for col, row in tiles:
            self.assertLessEqual(ring_distance(col, row,
                                               center_col, center_row), 5)

    def test_great_circle_distance_known_values(self):
        self.assertAlmostEqual(
            great_circle_distance(0.0, 0.0, math.pi / 2, 0.0),
            math.pi / 2)
        self.assertAlmostEqual(
            great_circle_distance(math.pi - 0.01, 0.0,
                                  -math.pi + 0.01, 0.0), 0.02)


if __name__ == "__main__":
    unittest.main()
