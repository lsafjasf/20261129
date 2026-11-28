"""First-order Ambisonics (FOA) spherical-harmonic rotation utilities.

Pure standard-library implementation. See ``ambisonics.rotation`` for the
conventions (coordinate handedness, angle signs, channel order).
"""

from .rotation import (
    ACN_CHANNELS,
    FUMA_CHANNELS,
    buggy_head_yaw_acn_matrix,
    build_acn_matrix,
    build_fuma_matrix,
    direction_from_angles,
    angles_from_direction,
    euler_rotation,
    head_yaw_soundfield,
    rotate_acn,
    rotate_fuma,
    encode_acn,
    encode_fuma,
    decode_direction_acn,
    decode_direction_fuma,
    rot_x,
    rot_y,
    rot_z,
    relative_energy_error,
    frame_energy,
    flip_to_y_right,
)

__all__ = [
    "ACN_CHANNELS",
    "FUMA_CHANNELS",
    "buggy_head_yaw_acn_matrix",
    "build_acn_matrix",
    "build_fuma_matrix",
    "direction_from_angles",
    "angles_from_direction",
    "euler_rotation",
    "head_yaw_soundfield",
    "rotate_acn",
    "rotate_fuma",
    "encode_acn",
    "encode_fuma",
    "decode_direction_acn",
    "decode_direction_fuma",
    "rot_x",
    "rot_y",
    "rot_z",
    "relative_energy_error",
    "frame_energy",
    "flip_to_y_right",
]
