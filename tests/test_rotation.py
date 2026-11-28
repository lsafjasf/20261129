"""Direction-by-direction and energy checks for FOA rotation.

Run with ``python3 -m unittest discover -s tests -v`` (no third parties).
"""

import math
import unittest

from ambisonics import rotation as rot


TOL = 1e-9


def assert_direction_close(test_case, actual, expected, tol=TOL):
    test_case.assertEqual(len(actual), len(expected))
    for actual_component, expected_component in zip(actual, expected):
        test_case.assertAlmostEqual(
            actual_component, expected_component, delta=tol
        )


class AngleConventionTests(unittest.TestCase):
    def test_positive_azimuth_points_left(self):
        # +y is the left channel; az=+90 must land exactly on +y.
        direction = rot.direction_from_angles(90.0, 0.0)
        assert_direction_close(self, direction, (0.0, 1.0, 0.0))

    def test_elevation_points_up(self):
        direction = rot.direction_from_angles(0.0, 90.0)
        assert_direction_close(self, direction, (0.0, 0.0, 1.0))

    def test_angle_round_trip(self):
        for az in (-170.0, -45.0, 0.0, 30.0, 123.0):
            for el in (-60.0, -15.0, 0.0, 45.0, 80.0):
                direction = rot.direction_from_angles(az, el)
                decoded_az, decoded_el = rot.angles_from_direction(direction)
                self.assertAlmostEqual(decoded_az, az, delta=TOL)
                self.assertAlmostEqual(decoded_el, el, delta=TOL)


class ChannelOrderTests(unittest.TestCase):
    def test_acn_encodes_y_z_x(self):
        direction = rot.direction_from_angles(90.0, 0.0)  # +y source
        acn = rot.encode_acn(direction)
        self.assertEqual(rot.ACN_CHANNELS, ("W", "Y", "Z", "X"))
        self.assertAlmostEqual(acn[0], 1.0, delta=TOL)  # W
        self.assertAlmostEqual(acn[1], 1.0, delta=TOL)  # Y = y
        self.assertAlmostEqual(acn[2], 0.0, delta=TOL)  # Z
        self.assertAlmostEqual(acn[3], 0.0, delta=TOL)  # X

    def test_fuma_encodes_scaled_x_y_z(self):
        direction = rot.direction_from_angles(0.0, 0.0)  # +x source
        fuma = rot.encode_fuma(direction)
        self.assertEqual(rot.FUMA_CHANNELS, ("W", "X", "Y", "Z"))
        self.assertAlmostEqual(fuma[0], 1.0, delta=TOL)
        self.assertAlmostEqual(fuma[1], math.sqrt(0.5), delta=TOL)
        self.assertAlmostEqual(fuma[2], 0.0, delta=TOL)
        self.assertAlmostEqual(fuma[3], 0.0, delta=TOL)

    def test_fuma_and_acn_hold_same_direction(self):
        direction = rot.direction_from_angles(-55.0, 25.0)
        decoded_acn = rot.decode_direction_acn(rot.encode_acn(direction))
        decoded_fuma = rot.decode_direction_fuma(rot.encode_fuma(direction))
        assert_direction_close(self, decoded_acn, direction)
        assert_direction_close(self, decoded_fuma, direction)


class RotationSemanticsTests(unittest.TestCase):
    def test_head_yaw_moves_front_source_to_listener_right(self):
        # Head turns left 30 deg: a fixed front source appears at az -30,
        # i.e. on the listener's right. Elevation stays exactly zero.
        source = rot.direction_from_angles(0.0, 0.0)
        field_rotation = rot.head_yaw_soundfield(30.0)
        encoded = rot.rotate_acn(rot.encode_acn(source), field_rotation)
        az, el = rot.angles_from_direction(
            rot.decode_direction_acn(encoded)
        )
        self.assertAlmostEqual(az, -30.0, delta=TOL)
        self.assertAlmostEqual(el, 0.0, delta=TOL)

    def test_pitch_keeps_left_right_sign_but_changes_elevation(self):
        # Head pitches up (+25 deg, nose toward +z). The fixed world field
        # is counter-rotated by Ry(+25)^T = Ry(-25). A front source at
        # +20 deg elevation then sits at +45 deg relative to the tilted
        # forward axis, i.e. it has moved downward in the head frame.
        field_rotation = rot.transpose3(rot.rot_y(25.0))
        front = rot.direction_from_angles(0.0, 20.0)
        front_encoded = rot.rotate_acn(
            rot.encode_acn(front), field_rotation
        )
        front_az, front_el = rot.angles_from_direction(
            rot.decode_direction_acn(front_encoded)
        )
        self.assertAlmostEqual(front_az, 0.0, delta=TOL)
        self.assertAlmostEqual(front_el, 45.0, delta=TOL)

        # A pure side (left) source has no x component, so pitch about y
        # leaves it untouched: the left/right channel is never flipped.
        left = rot.direction_from_angles(90.0, 0.0)
        left_encoded = rot.rotate_acn(
            rot.encode_acn(left), field_rotation
        )
        left_az, left_el = rot.angles_from_direction(
            rot.decode_direction_acn(left_encoded)
        )
        self.assertAlmostEqual(left_az, 90.0, delta=TOL)
        self.assertAlmostEqual(left_el, 0.0, delta=TOL)

    def test_fuma_and_acn_rotation_agree(self):
        matrix3 = rot.euler_rotation(
            yaw_deg=37.0, pitch_deg=-19.0, roll_deg=11.0
        )
        direction = rot.direction_from_angles(-62.0, 28.0)
        acn_out = rot.rotate_acn(rot.encode_acn(direction), matrix3)
        fuma_out = rot.rotate_fuma(rot.encode_fuma(direction), matrix3)
        assert_direction_close(
            self,
            rot.decode_direction_acn(acn_out),
            rot.decode_direction_fuma(fuma_out),
        )

    def test_rotation_matches_cartesian_vector_rotation(self):
        matrix3 = rot.euler_rotation(
            yaw_deg=-41.0, pitch_deg=23.0, roll_deg=-8.0
        )
        for az in (-150.0, -30.0, 20.0, 95.0, 170.0):
            for el in (-70.0, -10.0, 0.0, 33.0, 75.0):
                direction = rot.direction_from_angles(az, el)
                expected = rot.matvec3(matrix3, direction)
                encoded = rot.rotate_acn(
                    rot.encode_acn(direction), matrix3
                )
                assert_direction_close(
                    self, rot.decode_direction_acn(encoded), expected
                )


class EnergyConservationTests(unittest.TestCase):
    def test_rotation_matrices_are_orthogonal(self):
        for builder in (rot.build_acn_matrix, rot.build_fuma_matrix):
            matrix4 = builder(
                rot.euler_rotation(
                    yaw_deg=51.0, pitch_deg=-27.0, roll_deg=13.0
                )
            )
            product = tuple(
                tuple(
                    sum(matrix4[i][k] * matrix4[j][k] for k in range(4))
                    for j in range(4)
                )
                for i in range(4)
            )
            for i in range(4):
                for j in range(4):
                    expected = 1.0 if i == j else 0.0
                    self.assertAlmostEqual(product[i][j], expected, delta=TOL)

    def test_energy_is_preserved_for_every_grid_direction(self):
        matrix3 = rot.euler_rotation(
            yaw_deg=43.0, pitch_deg=-31.0, roll_deg=17.0
        )
        worst_acn = 0.0
        worst_fuma = 0.0
        for az in range(-180, 181, 15):
            for el in range(-75, 76, 15):
                direction = rot.direction_from_angles(float(az), float(el))
                acn_before = rot.encode_acn(direction)
                acn_after = rot.rotate_acn(acn_before, matrix3)
                worst_acn = max(
                    worst_acn,
                    rot.relative_energy_error(acn_before, acn_after),
                )
                fuma_before = rot.encode_fuma(direction)
                fuma_after = rot.rotate_fuma(fuma_before, matrix3)
                worst_fuma = max(
                    worst_fuma,
                    rot.relative_energy_error(fuma_before, fuma_after),
                )
        self.assertLess(worst_acn, TOL)
        self.assertLess(worst_fuma, TOL)


class BugReproductionTests(unittest.TestCase):
    def test_buggy_yaw_reverses_left_right_but_keeps_elevation(self):
        yaw = 30.0
        source = rot.direction_from_angles(10.0, 20.0)
        buggy_matrix = rot.buggy_head_yaw_acn_matrix(yaw)
        encoded_source = rot.encode_acn(source)

        # Reference outputs: correct code applies Rz(-yaw); the buggy
        # matrix applies Rz(+yaw), i.e. it misses the head inverse.
        correct_frame = rot.rotate_acn(
            encoded_source, rot.head_yaw_soundfield(yaw)
        )
        reference_buggy_frame = rot.rotate_acn(
            encoded_source, rot.rot_z(yaw)
        )
        buggy_frame = tuple(
            sum(buggy_matrix[i][j] * encoded_source[j] for j in range(4))
            for i in range(4)
        )
        assert_direction_close(
            self,
            rot.decode_direction_acn(buggy_frame),
            rot.decode_direction_acn(reference_buggy_frame),
        )

        correct_az, correct_el = rot.angles_from_direction(
            rot.decode_direction_acn(correct_frame)
        )
        buggy_az, buggy_el = rot.angles_from_direction(
            rot.decode_direction_acn(buggy_frame)
        )
        # Pure yaw cannot touch z: elevation handling stays correct.
        self.assertAlmostEqual(buggy_el, correct_el, delta=TOL)
        self.assertAlmostEqual(buggy_el, 20.0, delta=TOL)
        # The azimuth moves with the opposite sign (left/right reversal).
        self.assertNotAlmostEqual(buggy_az, correct_az, delta=TOL)

        # Canonical front source: correct code moves it right, bug left.
        front = rot.encode_acn(rot.direction_from_angles(0.0, 0.0))
        correct_front_az, _ = rot.angles_from_direction(
            rot.decode_direction_acn(
                rot.rotate_acn(front, rot.head_yaw_soundfield(yaw))
            )
        )
        buggy_front_az, _ = rot.angles_from_direction(
            rot.decode_direction_acn(
                tuple(
                    sum(buggy_matrix[i][j] * front[j] for j in range(4))
                    for i in range(4)
                )
            )
        )
        self.assertAlmostEqual(correct_front_az, -yaw, delta=TOL)
        self.assertAlmostEqual(buggy_front_az, yaw, delta=TOL)

    def test_buggy_block_is_still_a_proper_rotation(self):
        matrix4 = rot.buggy_head_yaw_acn_matrix(30.0)
        # Determinant of the embedded 3x3 directional block.
        block = tuple(row[1:] for row in matrix4[1:])

        def det3(matrix):
            return (
                matrix[0][0]
                * (matrix[1][1] * matrix[2][2] - matrix[1][2] * matrix[2][1])
                - matrix[0][1]
                * (matrix[1][0] * matrix[2][2] - matrix[1][2] * matrix[2][0])
                + matrix[0][2]
                * (matrix[1][0] * matrix[2][1] - matrix[1][1] * matrix[2][0])
            )

        # Rz(+yaw) is itself a proper rotation (det +1); energy tests
        # therefore cannot catch the bug. Only the direction sign check
        # above reveals the left/right inversion.
        self.assertAlmostEqual(det3(block), 1.0, delta=TOL)

    def test_y_right_frame_needs_conjugation(self):
        # A yaw matrix authored in a +y=right frame must be conjugated;
        # skipping it leaves azimuth with the wrong sign.
        yaw = 35.0
        native_left = rot.rot_z(yaw)
        conjugated = rot.flip_to_y_right(rot.rot_z(-yaw))
        assert_direction_close(
            self,
            rot.matvec3(conjugated, (1.0, 0.0, 0.0)),
            rot.matvec3(native_left, (1.0, 0.0, 0.0)),
        )


if __name__ == "__main__":
    unittest.main()
