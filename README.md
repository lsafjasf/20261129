# CENC subsample inspector and decryptor

Go implementation for ISO/IEC 23001-7 Common Encryption. It reads `tenc`,
`senc`, `saiz`, `saio`, `sgpd`/`sbgp` (`seig`) and builds an explicit interval
map for every sample.

The decryptor only transforms `bytesOfProtectedData`. `bytesOfClearData`,
uncovered trailing bytes, and all non-media boxes remain byte-for-byte
unchanged. This prevents the common failure where a whole NAL/sample is
treated as ciphertext and its clear tail becomes undecodable.

## Supported layouts

- Fragmented MP4: `moof/traf/tfhd`, `trun`, `senc`, `saiz`, `saio`, `sgpd`, `sbgp`
- Non-fragmented MP4: `stbl` sample tables (`stsz`/`stz2`, `stsc`, `stco`/`co64`)
- Auxiliary sample info supplied only through `saiz` + `saio`
- Schemes: `cenc`, `cens`, `cbc1`, `cbcs`
- 8-byte and 16-byte per-sample IVs, plus constant IVs
- AES-CTR counter continuity and CENC/CBC pattern encryption

## Key index

CENC identifies keys by a 128-bit KID. This tool assigns a stable one-based
`key_index` in first-use order and reports the KID for every sample. Missing
keys fail with both the file-local index and KID:

```text
key index 2 (kid ...) is not in the local key ring
```

## CLI

Inspect metadata and derived clear/protected ranges:

```sh
go run ./cmd/cenc inspect encrypted.mp4
go run ./cmd/cenc inspect -json encrypted.mp4
```

Decrypt with locally supplied keys:

```sh
go run ./cmd/cenc decrypt \
  -in encrypted.mp4 \
  -out decrypted.mp4 \
  -key 0123456789abcdef0123456789abcdef:00112233445566778899aabbccddeeff
```

`-key` takes `kid_hex:key_hex` and may be repeated for key rotation.

## Tests

```sh
go test ./...
go vet ./...
```

Tests generate all AES keys, KIDs, IVs, and media bytes at runtime with
`crypto/rand`. No external or embedded content key is used. Coverage includes:

- `senc` subsample ranges and `saiz` size agreement
- `saio` auxiliary-data fallback
- `sbgp` mapping to a `seig` group entry with a different KID
- fragmented and non-fragmented sample location
- `cenc`, `cens`, `cbc1`, and `cbcs`
- 8-byte and 16-byte IV handling
- missing-key diagnostics carrying the file-local key index

## Package API

```go
file, err := cenc.Parse(data)
clear, err := file.Decrypt(keyRing)
```

Each `Sample` exposes `Subsamples`, `Intervals`, `ClearBytes`,
`ProtectedBytes`, `TrailingClear`, `KID`, and `KeyIndex`. Note that `KID` is
inside the sample's `Params` field.
