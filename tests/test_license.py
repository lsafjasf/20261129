import tempfile
import unittest

from offlineplay.clock import TrustedInterval
from offlineplay.evidence import EvidenceLog
from offlineplay.keystore import KeyStore
from offlineplay.license import LicenseService


def interval(low, high):
    return TrustedInterval(low=low, high=high, bounded=True, anchored=True,
                           rollback_count=0)


class LicenseTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.keystore = KeyStore(self.tmp.name, "dev-1")
        self.log = EvidenceLog(self.tmp.name, self.keystore)
        self.service = LicenseService(self.log)

    def tearDown(self):
        self.tmp.cleanup()

    def _grant(self, epoch_id="e1", start=0.0, end=1_000.0):
        self.service.grant(epoch_id, ["m1", "m2"], start, end, "server")

    def test_grant_and_reconstruct(self):
        self._grant()
        rebuilt = LicenseService(EvidenceLog(self.tmp.name,
                                             KeyStore(self.tmp.name, "dev-1")))
        self.assertEqual(len(rebuilt.epochs()), 1)
        self.assertEqual(rebuilt.get("e1").status, "active")

    def test_revoke_is_immediate_and_persistent(self):
        self._grant()
        self.service.revoke("e1", "abuse detected", "server")
        rebuilt = LicenseService(EvidenceLog(self.tmp.name,
                                             KeyStore(self.tmp.name, "dev-1")))
        epoch = rebuilt.get("e1")
        self.assertEqual(epoch.status, "revoked")
        self.assertEqual(epoch.revoke_reason, "abuse detected")
        self.assertEqual(rebuilt.active_epochs_for("m1"), ())

    def test_extend_moves_end_but_cannot_shorten(self):
        self._grant(end=1_000.0)
        self.service.extend("e1", 2_000.0, "server")
        self.assertEqual(self.service.get("e1").end_at, 2_000.0)
        with self.assertRaises(Exception):
            self.service.extend("e1", 1_500.0, "server")

    def test_duplicate_epoch_rejected(self):
        self._grant()
        with self.assertRaises(Exception):
            self._grant()

    def test_evaluate_inside_window(self):
        self._grant(start=100.0, end=500.0)
        verdict = self.service.evaluate("m1", interval(200.0, 210.0))
        self.assertTrue(verdict.usable)
        self.assertEqual(verdict.epoch.epoch_id, "e1")

    def test_evaluate_uncertain_when_interval_overlaps_expiry(self):
        self._grant(start=0.0, end=500.0)
        verdict = self.service.evaluate("m1", interval(480.0, 520.0))
        self.assertFalse(verdict.usable)
        self.assertEqual(verdict.reason, "LICENSE_TIME_UNCERTAIN")

    def test_evaluate_provable_expiry_and_early_start(self):
        self._grant(start=100.0, end=500.0)
        expired = self.service.evaluate("m1", interval(600.0, 610.0))
        self.assertEqual(expired.reason, "LICENSE_EXPIRED")
        early = self.service.evaluate("m1", interval(10.0, 20.0))
        self.assertEqual(early.reason, "LICENSE_NOT_YET_VALID")

    def test_evaluate_media_scope_and_missing_license(self):
        self._grant()
        self.assertEqual(
            self.service.evaluate("other", interval(100.0, 110.0)).reason,
            "NO_ACTIVE_LICENSE",
        )
        empty_dir = tempfile.TemporaryDirectory()
        self.addCleanup(empty_dir.cleanup)
        fresh = LicenseService(
            EvidenceLog(empty_dir.name, KeyStore(empty_dir.name, "dev-1"))
        )
        self.assertEqual(
            fresh.evaluate("m1", interval(100.0, 110.0)).reason,
            "NO_ACTIVE_LICENSE",
        )

    def test_supersede_links_successor(self):
        self._grant("e1")
        self.service.grant("e2", ["m1"], 0.0, 2_000.0, "server",
                           replaces_epoch="e1")
        self.assertEqual(self.service.get("e1").superseded_by, "e2")


if __name__ == "__main__":
    unittest.main()

