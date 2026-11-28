import unittest

from playercaps import (
    CapabilityEntry,
    CapabilityMatrix,
    ColorDepth,
    PlaybackOutcome,
    PlaybackRequest,
    Player,
    Resolution,
    RobustnessLevel,
    UnsatisfiableRequestError,
)
from playercaps.models import RESOLUTION_FHD, RESOLUTION_UHD


def limited_device() -> CapabilityMatrix:
    """Device whose protected path tops out at FHD/8-bit, while the normal
    pipeline can decode UHD/10-bit."""
    m = CapabilityMatrix()
    m.add(CapabilityEntry(RobustnessLevel.NONE, RESOLUTION_UHD, ColorDepth.BIT_10))
    m.add(CapabilityEntry(RobustnessLevel.SW_CRYPTO, RESOLUTION_UHD, ColorDepth.BIT_10))
    m.add(
        CapabilityEntry(
            RobustnessLevel.HW_ALL,
            RESOLUTION_FHD,
            ColorDepth.BIT_8,
            protected_path=True,
        )
    )
    return m


class TestPreStartRejection(unittest.TestCase):
    def setUp(self) -> None:
        self.player = Player(limited_device())

    def test_uhd_hdr_on_protected_path_rejected_before_start(self) -> None:
        req = PlaybackRequest(RESOLUTION_UHD, ColorDepth.BIT_10, RobustnessLevel.HW_ALL)
        result = self.player.check(req)
        self.assertFalse(result.ok)
        self.assertTrue(any("exceeds device limits" in v for v in result.violations))
        with self.assertRaises(UnsatisfiableRequestError) as ctx:
            self.player.start(req)
        self.assertIn("3840x2160", str(ctx.exception))

    def test_missing_protected_path_rejected(self) -> None:
        m = CapabilityMatrix()
        m.add(CapabilityEntry(RobustnessLevel.NONE, RESOLUTION_UHD, ColorDepth.BIT_10))
        player = Player(m)
        req = PlaybackRequest(RESOLUTION_FHD, ColorDepth.BIT_8, RobustnessLevel.HW_CRYPTO)
        result = player.check(req)
        self.assertFalse(result.ok)
        self.assertTrue(any("no protected video path" in v for v in result.violations))

    def test_color_depth_limit_reported(self) -> None:
        req = PlaybackRequest(RESOLUTION_FHD, ColorDepth.BIT_10, RobustnessLevel.HW_ALL)
        result = self.player.check(req)
        self.assertFalse(result.ok)
        self.assertTrue(any("BIT_8" in v for v in result.violations))


class TestOutcomeDistinction(unittest.TestCase):
    def setUp(self) -> None:
        self.player = Player(limited_device())

    def test_protected_path_ok_when_satisfiable(self) -> None:
        req = PlaybackRequest(RESOLUTION_FHD, ColorDepth.BIT_8, RobustnessLevel.HW_ALL)
        result = self.player.start(req)
        self.assertIs(result.outcome, PlaybackOutcome.PROTECTED_PATH_OK)
        self.assertTrue(result.used_protected_path)

    def test_normal_decode_ok_for_clear_high_quality(self) -> None:
        req = PlaybackRequest(RESOLUTION_UHD, ColorDepth.BIT_10, RobustnessLevel.NONE)
        result = self.player.start(req)
        self.assertIs(result.outcome, PlaybackOutcome.NORMAL_DECODE_OK)
        self.assertFalse(result.used_protected_path)

    def test_weakest_satisfying_level_is_chosen(self) -> None:
        req = PlaybackRequest(RESOLUTION_FHD, ColorDepth.BIT_8, RobustnessLevel.SW_CRYPTO)
        result = self.player.start(req)
        self.assertIs(result.outcome, PlaybackOutcome.NORMAL_DECODE_OK)
        self.assertIs(result.validation.selected_level, RobustnessLevel.SW_CRYPTO)


class TestMatrixIntegrity(unittest.TestCase):
    def test_hw_level_without_protected_path_is_inconsistent(self) -> None:
        with self.assertRaises(ValueError):
            CapabilityEntry(RobustnessLevel.HW_ALL, RESOLUTION_FHD, ColorDepth.BIT_8)

    def test_invalid_resolution_rejected(self) -> None:
        with self.assertRaises(ValueError):
            Resolution(0, 1080)


if __name__ == "__main__":
    unittest.main()
