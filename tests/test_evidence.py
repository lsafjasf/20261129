import json
import os
import tempfile
import unittest

from offlineplay.evidence import EvidenceLog, open_evidence_log
from offlineplay.keystore import KeyStore


class EvidenceLogTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = self.tmp.name
        self.keystore = KeyStore(self.dir, "dev-1")
        self.log = EvidenceLog(self.dir, self.keystore)

    def tearDown(self):
        self.tmp.cleanup()

    def test_append_rebuilds_chain(self):
        first = self.log.append("test_event", {"v": 1})
        second = self.log.append("test_event", {"v": 2})
        self.assertEqual(first.seq, 1)
        self.assertEqual(second.seq, 2)
        self.assertEqual(second.prev_hash, first.this_hash)

        rebuilt = EvidenceLog(self.dir, KeyStore(self.dir, "dev-1"))
        self.assertFalse(rebuilt.tainted)
        self.assertEqual(rebuilt.head_seq, 2)
        self.assertEqual([r.payload["v"] for r in rebuilt.replay()], [1, 2])

    def test_tampered_payload_is_detected(self):
        self.log.append("test_event", {"v": 1})
        self.log.append("test_event", {"v": 2})
        log_path = os.path.join(self.dir, "evidence.log")
        with open(log_path, "r", encoding="utf-8") as handle:
            lines = handle.readlines()
        envelope = json.loads(lines[1])
        envelope["payload"]["v"] = 999
        lines[1] = json.dumps(envelope, sort_keys=True) + "\n"
        with open(log_path, "w", encoding="utf-8") as handle:
            handle.writelines(lines)

        rebuilt = EvidenceLog(self.dir, KeyStore(self.dir, "dev-1"))
        self.assertTrue(rebuilt.tainted)
        codes = {issue.code for issue in rebuilt.issues}
        self.assertIn("bad_hash", codes)
        self.assertIn("bad_signature", codes)

    def test_deleted_record_breaks_chain_and_pin(self):
        for value in range(3):
            self.log.append("test_event", {"v": value})
        log_path = os.path.join(self.dir, "evidence.log")
        with open(log_path, "r", encoding="utf-8") as handle:
            lines = handle.readlines()
        with open(log_path, "w", encoding="utf-8") as handle:
            handle.writelines(lines[:-1])
        rebuilt = EvidenceLog(self.dir, KeyStore(self.dir, "dev-1"))
        self.assertTrue(rebuilt.tainted)
        self.assertIn("pin_desync", {issue.code for issue in rebuilt.issues})

    def test_tainted_log_refuses_append(self):
        self.log.append("test_event", {"v": 1})
        os.remove(os.path.join(self.dir, "evidence.pin"))
        rebuilt = EvidenceLog(self.dir, KeyStore(self.dir, "dev-1"))
        self.assertTrue(rebuilt.tainted)
        with self.assertRaises(Exception):
            rebuilt.append("test_event", {"v": 2})

    def test_key_rotation_keeps_old_records_verifiable(self):
        self.log.append("test_event", {"v": 1})
        self.keystore.rotate()
        self.log.append("test_event", {"v": 2})
        rebuilt = EvidenceLog(self.dir, KeyStore(self.dir, "dev-1"))
        self.assertFalse(rebuilt.tainted)
        key_ids = {record.key_id for record in rebuilt.records()}
        self.assertEqual(len(key_ids), 2)

    def test_foreign_device_keystore_rejected(self):
        self.log.append("test_event", {"v": 1})
        with self.assertRaises(Exception):
            KeyStore(self.dir, "other-device")

    def test_open_helper(self):
        keystore, log = open_evidence_log(self.dir, "dev-1")
        self.assertIsInstance(log, EvidenceLog)
        self.assertEqual(log.head_seq, 0)


if __name__ == "__main__":
    unittest.main()

