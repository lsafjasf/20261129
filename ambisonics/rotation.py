"""Spherical-harmonic rotation for first-order Ambisonics (FOA, 4 channels).

Conventions (these three things are the usual sources of left/right bugs):

1. Coordinate handedness
   Right-handed world frame used throughout this module::

       +x = forward (in front of the listener)
       +y = left
       +z = up
       x cross y = z

   A second right-handed frame with ``+y = right`` (common in graphics /
   head-pose trackers) is supported via :func:`flip_to_y_right`.

2. Angle signs
   Azimuth ``az`` and elevation ``el`` are in degrees.
   Direction of a plane-wave source::

       u = (cos(el) cos(az), cos(el) sin(az), sin(el))

   so ``az > 0`` moves toward ``+y`` = the listener's LEFT.
   Rotation matrices are ACTIVE right-hand-rule rotations of a vector:
   a positive rotation about axis ``a`` is counter-clockwise when looking
   along ``+a`` toward the origin.

3. Channel order
   - ACN/SN3D (AmbiX):  [W, Y, Z, X] = [W, y, z, x], all gains 1.
   - FuMa (classic B):  [W, X, Y, Z] with X/Y/Z scaled by sqrt(1/2).

For a rigid rotation of the sound field by 3x3 matrix ``R``, the order-0
channel W is invariant and the directional part rotates like a Cartesian
vector. For head rotation ``H`` the encoded field must be rotated by the
inverse, ``R = H^T`` (orthogonal), so that a fixed world source stays
externalised while the listener turns.
"""

import math


ACN_CHANNELS = ("W", "Y", "Z", "X")
FUMA_CHANNELS = ("W", "X", "Y", "Z")

_SQRT_HALF = math.sqrt(0.5)
_EPS = 1e-12


def _cosd(angle_deg):
    return math.cos(math.radians(angle_deg))


def _sind(angle_deg):
    return math.sin(math.radians(angle_deg))


def identity3():
    return ((1.0, 0.0, 0.0), (0.0, 1.0, 0.0), (0.0, 0.0, 1.0))


def matmul3(a, b):
    return tuple(
        tuple(sum(a[i][k] * b[k][j] for k in range(3)) for j in range(3))
        for i in range(3)
    )


def transpose3(a):
    return tuple(tuple(a[j][i] for j in range(3)) for i in range(3))


def matvec3(a, v):
    return tuple(sum(a[i][j] * v[j] for j in range(3)) for i in range(3))


def rot_x(angle_deg):
    """Active right-hand-rule rotation about +x (roll/pitch primitive)."""
    c, s = _cosd(angle_deg), _sind(angle_deg)
    return (
        (1.0, 0.0, 0.0),
        (0.0, c, -s),
        (0.0, s, c),
    )


def rot_y(angle_deg):
    """Active right-hand-rule rotation about +y (pitch primitive)."""
    c, s = _cosd(angle_deg), _sind(angle_deg)
    return (
        (c, 0.0, s),
        (0.0, 1.0, 0.0),
        (-s, 0.0, c),
    )


def rot_z(angle_deg):
    """Active right-hand-rule rotation about +z (yaw primitive).

    Positive angle takes +x toward +y, i.e. forward toward left.
    """
    c, s = _cosd(angle_deg), _sind(angle_deg)
    return (
        (c, -s, 0.0),
        (s, c, 0.0),
        (0.0, 0.0, 1.0),
    )


def euler_rotation(yaw_deg=0.0, pitch_deg=0.0, roll_deg=0.0):
    """Combined active rotation R = Rz(yaw) @ Ry(pitch) @ Rx(roll).

    Applied to a column vector, roll first, then pitch, then yaw.
    """
    return matmul3(
        rot_z(yaw_deg), matmul3(rot_y(pitch_deg), rot_x(roll_deg))
    )


def head_yaw_soundfield(yaw_left_deg):
    """Sound-field rotation for a head turned left by ``yaw_left_deg``.

    A head turn to the left is a +z active rotation of the head frame.
    The fixed world field must be counter-rotated by its inverse.
    """
    head = rot_z(yaw_left_deg)
    return transpose3(head)


def flip_to_y_right(matrix3):
    """Adapt a rotation from the +y=left frame to a +y=right frame.

    If a caller supplies matrices built in a ``+x forward, +y right,
    +z up`` frame (still right-handed), conjugate by the y-axis mirror
    ``S = diag(1, -1, 1)`` before use in this module.
    """
    mirror = ((1.0, 0.0, 0.0), (0.0, -1.0, 0.0), (0.0, 0.0, 1.0))
    return matmul3(mirror, matmul3(matrix3, mirror))


def direction_from_angles(az_deg, el_deg):
    """Unit source direction ``u`` from azimuth/elevation in degrees."""
    ce = _cosd(el_deg)
    return (ce * _cosd(az_deg), ce * _sind(az_deg), _sind(el_deg))


def angles_from_direction(direction):
    """Inverse of :func:`direction_from_angles`, returned as (az, el)."""
    x, y, z = direction
    norm = math.sqrt(x * x + y * y + z * z)
    x, y, z = x / norm, y / norm, z / norm
    el = math.degrees(math.asin(max(-1.0, min(1.0, z))))
    az = math.degrees(math.atan2(y, x))
    return az, el


def _acn_directional(direction):
    # ACN/SN3D channels 1..3 are [Y, Z, X] -> components [y, z, x].
    x, y, z = direction
    return (y, z, x)


def _direction_from_acn(channels123):
    y, z, x = channels123
    return (x, y, z)


def encode_acn(direction):
    """Encode a unit-amplitude plane wave as ACN/SN3D [W, Y, Z, X]."""
    y, z, x = _acn_directional(direction)
    return (1.0, y, z, x)


def encode_fuma(direction):
    """Encode a unit-amplitude plane wave as FuMa [W, X, Y, Z].

    FuMa order-1 components carry the 1/sqrt(2) normalisation factor.
    """
    x, y, z = direction
    return (1.0, _SQRT_HALF * x, _SQRT_HALF * y, _SQRT_HALF * z)


def decode_direction_acn(acn):
    """Intensity-vector direction estimate from ACN/SN3D channels."""
    w, y, z, x = acn
    scale = w if abs(w) > _EPS else 1.0
    direction = (x / scale, y / scale, z / scale)
    norm = math.sqrt(sum(component * component for component in direction))
    return tuple(component / norm for component in direction)


def decode_direction_fuma(fuma):
    """Intensity-vector direction estimate from FuMa channels."""
    w, x, y, z = (
        fuma[0],
        fuma[1] / _SQRT_HALF,
        fuma[2] / _SQRT_HALF,
        fuma[3] / _SQRT_HALF,
    )
    scale = w if abs(w) > _EPS else 1.0
    direction = (x / scale, y / scale, z / scale)
    norm = math.sqrt(sum(component * component for component in direction))
    return tuple(component / norm for component in direction)


def build_acn_matrix(matrix3):
    """Lift a 3x3 Cartesian rotation onto ACN/SN3D [W, Y, Z, X].

    Channels 1..3 store components in order (y, z, x), so the 3x3 block
    is the (y, z, x) permutation of the Cartesian matrix.
    """
    r = matrix3
    # Rows/columns in component order (y=1, z=2, x=0).
    p = (1, 2, 0)
    block = tuple(tuple(r[p[i]][p[j]] for j in range(3)) for i in range(3))
    return (
        (1.0, 0.0, 0.0, 0.0),
        (0.0, block[0][0], block[0][1], block[0][2]),
        (0.0, block[1][0], block[1][1], block[1][2]),
        (0.0, block[2][0], block[2][1], block[2][2]),
    )


def build_fuma_matrix(matrix3):
    """Lift a 3x3 Cartesian rotation onto FuMa [W, X, Y, Z].

    The sqrt(1/2) factors on X/Y/Z appear on both sides of the block,
    so they cancel and the directional block is the Cartesian matrix
    itself in (x, y, z) order.
    """
    r = matrix3
    return (
        (1.0, 0.0, 0.0, 0.0),
        (0.0, r[0][0], r[0][1], r[0][2]),
        (0.0, r[1][0], r[1][1], r[1][2]),
        (0.0, r[2][0], r[2][1], r[2][2]),
    )


def _matvec4(matrix4, vector4):
    return tuple(
        sum(matrix4[i][j] * vector4[j] for j in range(4)) for i in range(4)
    )


def rotate_acn(acn, matrix3):
    """Rotate one ACN/SN3D frame by Cartesian matrix ``matrix3``."""
    return _matvec4(build_acn_matrix(matrix3), acn)


def rotate_fuma(fuma, matrix3):
    """Rotate one FuMa frame by Cartesian matrix ``matrix3``."""
    return _matvec4(build_fuma_matrix(matrix3), fuma)


def buggy_head_yaw_acn_matrix(yaw_left_deg):
    """Reproduce the reported bug: left/right reverses under head yaw.

    The correct sound-field matrix is ``Rz(-yaw)``. Using the head
    rotation itself ``Rz(+yaw)`` (i.e. dropping the inverse) rotates the
    field the same way as the head. Elevation is untouched because both
    are pure yaw matrices, but azimuth moves with the wrong sign, so a
    source that should pass across the front to the right is mirrored.
    """
    return build_acn_matrix(rot_z(yaw_left_deg))


def frame_energy(frame):
    """Sum of squared channel gains for one FOA frame."""
    return sum(channel * channel for channel in frame)


def relative_energy_error(before, after):
    """|E_after - E_before| / E_before; the energy-conservation residual."""
    energy_before = frame_energy(before)
    if energy_before <= _EPS:
        raise ValueError("cannot compute relative error on a zero frame")
    return abs(frame_energy(after) - energy_before) / energy_before
