# fMP4 append validator

Validate an appended fragmented MP4 stream and keep only the longest complete
prefix. Validation stops at the first bad fragment and never searches ahead for
a later `moof`.

Checks:

- `mfhd` sequence numbers advance by exactly one, including `uint32` wrap.
- Per-track `tfdt` base decode times do not overlap the previous fragment.
- Every `trun` sample size is accounted for, including `tfhd` defaults, and the
  total must match the complete `mdat` payload.
- A truncated box header or `mdat` invalidates that whole fragment.
- A `moof` embedded inside `mdat` is rejected as a spliced residual segment.

API:

```go
prefix, err := fmp4.Validate(data)
result := fmp4.Inspect(data)
```

`Validate` returns the input unchanged on success. On failure it returns the
bytes through the last complete fragment plus a `*ValidationError`; `Inspect`
also reports fragment boundaries, sample totals, and the first failing offset.
The returned prefix aliases the input buffer.

Run the CLI against a recording:

```sh
go run ./cmd/fmp4check -out repaired.mp4 broken.mp4
```

Tests build all MP4 boxes in memory from seeded random sample data; no binary
fixtures are checked in.
