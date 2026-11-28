# Fixed AV1 fixture

`base.obu` is the concatenated temporal-unit payloads from an IVF stream:

```bash
ffmpeg -f lavfi -i testsrc2=size=128x64:rate=2 -frames:v 3 \
  -c:v libaom-av1 -cpu-used 8 -crf 40 -g 4 -tiles 2x1 \
  -f ivf base.ivf
```

The fixture is 2098 bytes, uses 128x64 yuv420p Main profile, one tile row,
two tile columns, and contains one key frame followed by two inter frames.
Tests split frame OBUs into frame-header and per-tile tile-group OBUs so the
network duplicate/truncation cases are deterministic.
