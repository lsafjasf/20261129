# 20261129

Repository initialized for 20261129.

## Player capability matrix (`playercaps`)

Validates playback requests against a device capability matrix before startup,
so unsatisfiable combinations are rejected instead of failing mid-playback.

- **Matrix dimensions**: `Resolution`, `ColorDepth` (8/10/12-bit), and
  `RobustnessLevel` (`NONE` → `HW_ALL`, mirroring the Widevine L3→L1 ladder).
- **Pre-start rejection**: `Player.check()` / `Player.start()` validate the
  requested combination; `start()` raises `UnsatisfiableRequestError` listing
  every violation (e.g. UHD/10-bit requested on a device whose protected path
  tops out at FHD/8-bit).
- **Outcome distinction**: `PlaybackResult.outcome` separates
  `NORMAL_DECODE_OK` (regular pipeline) from `PROTECTED_PATH_OK` (protected
  video path was available and used).

Run the tests and demo:

```sh
python3 -m unittest discover -s tests -v
python3 examples/demo.py
```
