"""Direction-by-direction verification of FOA spherical-harmonic rotation.

Prints, for a grid of source directions and both ACN/SN3D and FuMa channel
orders:
  * decoded azimuth/elevation after rotation vs. the Cartesian reference;
  * the left/right (azimuth sign) and elevation checks;
  * the relative pre/post energy-conservation error.

It also runs the reported buggy yaw matrix to demonstrate the left/right
reversal with elevation still correct.

Usage:  python3 verify_directions.py
"""

import math

from ambisonics import rotation as rot


TOL = 1e-9
ANGLE_GATE_DEG = 1e-6


def angular_error_deg(direction_a, direction_b):
    dot = sum(a * b for a, b in zip(direction_a, direction_b))
    dot = max(-1.0, min(1.0, dot))
    return math.degrees(math.acos(dot))


def angle_difference_deg(angle_a, angle_b):
    difference = (angle_a - angle_b + 180.0) % 360.0 - 180.0
    return abs(difference)


def check_case(label, encode, rotate_frame, decode, direction, matrix3):
    before = encode(direction)
    after = rotate_frame(before, matrix3)
    expected = rot.matvec3(matrix3, direction)
    decoded = decode(after)
    error_deg = angular_error_deg(decoded, expected)
    energy_error = rot.relative_energy_error(before, after)
    expected_az, expected_el = rot.angles_from_direction(expected)
    decoded_az, decoded_el = rot.angles_from_direction(decoded)
    left_right_ok = (
        (decoded_az > TOL) == (expected_az > TOL)
        or abs(decoded_az) <= ANGLE_GATE_DEG
        or abs(expected_az) <= ANGLE_GATE_DEG
    )
    elevation_ok = abs(decoded_el - expected_el) <= ANGLE_GATE_DEG
    return (
        label,
        expected_az,
        expected_el,
        decoded_az,
        decoded_el,
        error_deg,
        energy_error,
        left_right_ok and elevation_ok,
    )


def main():
    matrix3 = rot.euler_rotation(
        yaw_deg=43.0, pitch_deg=-31.0, roll_deg=17.0
    )
    print("rotation R = Rz(43) @ Ry(-31) @ Rx(17), frame +x fwd/+y left/+z up")
    header = (
        f"{'order':<9}{'az_in':>7}{'el_in':>7}{'az_ref':>9}{'el_ref':>9}"
        f"{'az_got':>9}{'el_got':>9}{'ang_err':>12}{'energy_err':>14}"
    )
    print(header)
    print("-" * len(header))

    worst_angular = 0.0
    worst_energy = 0.0
    failures = 0
    for az in range(-180, 181, 30):
        for el in range(-60, 61, 30):
            direction = rot.direction_from_angles(float(az), float(el))
            for label, encode, rotate_frame, decode in (
                ("ACN", rot.encode_acn, rot.rotate_acn, rot.decode_direction_acn),
                ("FuMa", rot.encode_fuma, rot.rotate_fuma, rot.decode_direction_fuma),
            ):
                result = check_case(
                    label,
                    encode,
                    rotate_frame,
                    decode,
                    direction,
                    matrix3,
                )
                (
                    case_label,
                    ref_az,
                    ref_el,
                    got_az,
                    got_el,
                    ang_err,
                    energy_err,
                    sign_ok,
                ) = result
                stable_ang_err = max(
                    angle_difference_deg(got_az, ref_az),
                    abs(got_el - ref_el),
                )
                worst_angular = max(worst_angular, stable_ang_err)
                worst_energy = max(worst_energy, energy_err)
                if stable_ang_err > ANGLE_GATE_DEG or not sign_ok:
                    failures += 1
                print(
                    f"{case_label:<9}{az:>7}{el:>7}{ref_az:>9.3f}"
                    f"{ref_el:>9.3f}{got_az:>9.3f}{got_el:>9.3f}"
                    f"{stable_ang_err:>12.2e}{energy_err:>14.2e}"
                )

    print()
    print(f"worst angular error (deg): {worst_angular:.3e}")
    print(f"worst relative energy error: {worst_energy:.3e}")
    print(f"direction/sign failures: {failures}")

    demonstrate_bug()
    return 1 if failures or worst_angular > 1e-8 else 0


def demonstrate_bug():
    print()
    print("=== buggy head-yaw matrix (missing inverse, Rz(+yaw)) ===")
    yaw = 30.0
    buggy_matrix4 = rot.buggy_head_yaw_acn_matrix(yaw)
    correct_rotation = rot.head_yaw_soundfield(yaw)
    header = (
        f"{'az_in':>7}{'el_in':>7}{'correct_az':>12}{'buggy_az':>11}"
        f"{'correct_el':>12}{'buggy_el':>11}"
    )
    print(header)
    print("-" * len(header))
    for az in (-45.0, 0.0, 45.0):
        for el in (0.0, 20.0):
            source = rot.direction_from_angles(az, el)
            encoded = rot.encode_acn(source)
            correct_frame = rot.rotate_acn(encoded, correct_rotation)
            buggy_frame = tuple(
                sum(buggy_matrix4[i][j] * encoded[j] for j in range(4))
                for i in range(4)
            )
            correct_az, correct_el = rot.angles_from_direction(
                rot.decode_direction_acn(correct_frame)
            )
            buggy_az, buggy_el = rot.angles_from_direction(
                rot.decode_direction_acn(buggy_frame)
            )
            print(
                f"{az:>7.0f}{el:>7.0f}{correct_az:>12.3f}{buggy_az:>11.3f}"
                f"{correct_el:>12.3f}{buggy_el:>11.3f}"
            )
    print(
        "note: buggy and correct elevation columns match; azimuth columns"
        " carry opposite rotation, which is the reported L/R inversion."
    )


if __name__ == "__main__":
    raise SystemExit(main())
