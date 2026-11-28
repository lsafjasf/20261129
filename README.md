# 20261129

Repository initialized for 20261129.

## bdstn — Blu-ray STN_table menu mapper

Parses a Blu-ray playlist (`.mpls`) STN_table stream entries and
attributes, cross-checks them against the real program map (PAT/PMT)
of the referenced `.m2ts` clip, and maps each menu option (audio /
subtitle) to the underlying stream PID. Ambiguous or broken mappings
block menu submission.

### Usage

```
go run ./cmd/bdstn <playlist.mpls> [--stream-dir DIR]
```

`--stream-dir` defaults to `../STREAM` relative to the playlist
(standard `BDMV/PLAYLIST` + `BDMV/STREAM` layout). Exit code is `1`
when any PlayItem mapping is blocked.

### Blocking rules

- Duplicate language within one audio/subtitle group of a PlayItem.
- STN entry references a PID missing from the clip's PMT.
- Language mismatch between STN attributes and the PMT ISO 639
  descriptor.
- The clip's program map cannot be loaded at all.

Missing language in STN attributes only warns.

### Layout

- `internal/mpls` — `.mpls` playlist / STN_table parser
- `internal/m2ts` — BDAV (192-byte packet) PAT/PMT parser
- `internal/menu` — menu-option → stream mapping and validation
- `cmd/bdstn` — CLI
