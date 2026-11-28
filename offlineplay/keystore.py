"""Local integrity key management.

The HMAC key only protects evidence against silent local modification: it does
not make local state trustworthy for licensing decisions. Keys are bound to a
single device id and rotated on demand; the key id is embedded in every record
so verification survives rotation.
"""

from __future__ import annotations

import hashlib
import hmac
import json
import os
from dataclasses import dataclass

from .errors import TamperError

_KEY_FILE = "keystore.json"


def _random_key() -> str:
    return os.urandom(32).hex()


@dataclass(frozen=True)
class SigningKey:
    key_id: str
    secret: str

    @property
    def secret_bytes(self) -> bytes:
        return bytes.fromhex(self.secret)


class KeyStore:
    """Persists the device HMAC key(s) in a compact JSON document."""

    def __init__(self, state_dir: str, device_id: str):
        self._path = os.path.join(state_dir, _KEY_FILE)
        self._device_id = device_id
        self._keys: dict[str, SigningKey] = {}
        self._active: SigningKey | None = None
        self._load()

    def _load(self) -> None:
        if not os.path.exists(self._path):
            self._rotate(persist=True)
            return
        with open(self._path, "r", encoding="utf-8") as handle:
            doc = json.load(handle)
        if doc.get("device_id") != self._device_id:
            raise TamperError("keystore bound to a different device id")
        self._keys = {
            entry["key_id"]: SigningKey(entry["key_id"], entry["secret"])
            for entry in doc.get("keys", [])
        }
        active_id = doc.get("active_key_id")
        if active_id not in self._keys:
            raise TamperError("active signing key missing from keystore")
        self._active = self._keys[active_id]

    def _rotate(self, persist: bool) -> SigningKey:
        key_id = hashlib.sha256(os.urandom(32)).hexdigest()[:16]
        key = SigningKey(key_id=key_id, secret=_random_key())
        self._keys[key_id] = key
        self._active = key
        if persist:
            self.persist()
        return key

    def rotate(self) -> SigningKey:
        """Mint a fresh key, keeping old keys so prior records still verify."""
        return self._rotate(persist=True)

    def persist(self) -> None:
        assert self._active is not None
        doc = {
            "device_id": self._device_id,
            "active_key_id": self._active.key_id,
            "keys": [
                {"key_id": key.key_id, "secret": key.secret}
                for key in self._keys.values()
            ],
        }
        tmp_path = self._path + ".tmp"
        with open(tmp_path, "w", encoding="utf-8") as handle:
            json.dump(doc, handle, indent=2, sort_keys=True)
        os.replace(tmp_path, self._path)

    @property
    def active(self) -> SigningKey:
        assert self._active is not None
        return self._active

    def key_for(self, key_id: str) -> SigningKey:
        try:
            return self._keys[key_id]
        except KeyError as exc:
            raise TamperError(f"unknown key id in evidence: {key_id}") from exc

    def sign(self, payload: bytes) -> tuple[str, str]:
        key = self.active
        digest = hmac.new(key.secret_bytes, payload, hashlib.sha256).hexdigest()
        return key.key_id, digest

    def verify(self, key_id: str, payload: bytes, digest: str) -> bool:
        key = self.key_for(key_id)
        expected = hmac.new(key.secret_bytes, payload, hashlib.sha256).hexdigest()
        return hmac.compare_digest(expected, digest)

