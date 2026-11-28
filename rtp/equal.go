package rtp

import "bytes"

// EqualContent reports whether two RTP packets carry identical content at the
// same sequence position. Sequence number and SSRC are assumed to already match
// (the caller keys on them); every other semantic field is compared, including
// payload. Padding-only differences are ignored because padding is stripped
// during parsing and is not part of the media content.
func EqualContent(a, b *Packet) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Version != b.Version ||
		a.Padding != b.Padding ||
		a.Extension != b.Extension ||
		a.Marker != b.Marker ||
		a.PayloadType != b.PayloadType ||
		a.Timestamp != b.Timestamp ||
		a.ExtensionProfile != b.ExtensionProfile ||
		!equalU32(a.CSRC, b.CSRC) ||
		!bytes.Equal(a.ExtensionHeader, b.ExtensionHeader) ||
		!bytes.Equal(a.Payload, b.Payload) {
		return false
	}
	return true
}

func equalU32(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
