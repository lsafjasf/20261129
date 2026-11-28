// Package seq provides 16-bit RTP sequence-number arithmetic that is
// safe across the 65536-value wrap defined in RFC 3550.
package seq

const modulus = 1 << 16

// Diff returns the signed forward distance from base to value.
// A positive result means value is ahead of base in the stream;
// a negative result means it is behind. Values more than half the
// number space away are treated as behind to mirror RFC 3550.
func Diff(value, base uint16) int {
	forward := int(uint32(value-base) % modulus)
	if forward > modulus/2 {
		forward -= modulus
	}
	return forward
}

// Ahead reports whether value is strictly later than base.
func Ahead(value, base uint16) bool {
	return Diff(value, base) > 0
}

// Add advances value by the given (non-negative) distance with wrap.
func Add(value uint16, distance int) uint16 {
	distance %= modulus
	if distance < 0 {
		distance += modulus
	}
	return uint16((int(value) + distance) % modulus)
}
