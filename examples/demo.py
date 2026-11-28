"""Demo: a device whose protected path only supports FHD/8-bit is asked for
UHD/10-bit at the strongest robustness level, and is rejected pre-start."""

import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from playercaps import (
    CapabilityEntry,
    CapabilityMatrix,
    ColorDepth,
    PlaybackRequest,
    Player,
    RobustnessLevel,
    UnsatisfiableRequestError,
)
from playercaps.models import RESOLUTION_FHD, RESOLUTION_UHD

matrix = CapabilityMatrix()
matrix.add(CapabilityEntry(RobustnessLevel.NONE, RESOLUTION_UHD, ColorDepth.BIT_10))
matrix.add(CapabilityEntry(RobustnessLevel.SW_CRYPTO, RESOLUTION_UHD, ColorDepth.BIT_10))
matrix.add(
    CapabilityEntry(RobustnessLevel.HW_ALL, RESOLUTION_FHD, ColorDepth.BIT_8, protected_path=True)
)

player = Player(matrix)

try:
    player.start(PlaybackRequest(RESOLUTION_UHD, ColorDepth.BIT_10, RobustnessLevel.HW_ALL))
except UnsatisfiableRequestError as exc:
    print(f"rejected pre-start: {exc}")

result = player.start(PlaybackRequest(RESOLUTION_FHD, ColorDepth.BIT_8, RobustnessLevel.HW_ALL))
print(f"started: {result.outcome.name} (protected={result.used_protected_path})")

result = player.start(PlaybackRequest(RESOLUTION_UHD, ColorDepth.BIT_10, RobustnessLevel.NONE))
print(f"started: {result.outcome.name} (protected={result.used_protected_path})")
