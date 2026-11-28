package teletext

import "math/bits"

var hamming84Code [16]byte

type hamming84Result struct {
	value     byte
	valid     bool
	corrected bool
}

var hamming84Decode [256]hamming84Result

func init() {
	for value := 0; value < 16; value++ {
		hamming84Code[value] = encodeHamming84Unchecked(byte(value))
	}
	for raw := 0; raw < 256; raw++ {
		bestDistance := 9
		var best byte
		for value, code := range hamming84Code {
			distance := bits.OnesCount8(byte(raw) ^ code)
			if distance < bestDistance {
				bestDistance = distance
				best = byte(value)
			}
		}
		hamming84Decode[raw] = hamming84Result{
			value:     best,
			valid:     bestDistance < 2,
			corrected: bestDistance == 1,
		}
	}
}

// Hamming84Encode encodes the low nibble of value using the EBU Teletext
// Hamming 8/4 code. The returned byte is in least-significant-bit-first
// transmission order.
func Hamming84Encode(value byte) byte {
	return hamming84Code[value&0x0f]
}

// Hamming84Decode decodes one EBU Teletext Hamming 8/4 byte. A single-bit
// error is corrected; a double-bit error is rejected.
func Hamming84Decode(raw byte) (value byte, corrected bool, ok bool) {
	result := hamming84Decode[raw]
	return result.value, result.corrected, result.valid
}

func encodeHamming84Unchecked(value byte) byte {
	d1 := (value >> 0) & 1
	d2 := (value >> 1) & 1
	d3 := (value >> 2) & 1
	d4 := (value >> 3) & 1

	p1 := 1 ^ d1 ^ d3 ^ d4
	p2 := 1 ^ d1 ^ d2 ^ d4
	p3 := 1 ^ d1 ^ d2 ^ d3
	p4 := 1 ^ p1 ^ d1 ^ p2 ^ d2 ^ p3 ^ d3 ^ d4

	return p1<<0 | d1<<1 | p2<<2 | d2<<3 | p3<<4 | d3<<5 | p4<<6 | d4<<7
}

// ReverseBits8 reflects all eight bits. PES data_field stores Teletext
// codewords in bit-string order; reversing yields the lsb-first form used by
// Hamming and odd-parity decoding.
func ReverseBits8(value byte) byte {
	value = value>>4 | value<<4
	value = (value&0xcc)>>2 | (value&0x33)<<2
	value = (value&0xaa)>>1 | (value&0x55)<<1
	return value
}

// OddParityEncode adds the odd-parity bit used by Teletext display bytes.
func OddParityEncode(value byte) byte {
	value &= 0x7f
	if bits.OnesCount8(value)%2 == 0 {
		value |= 0x80
	}
	return value
}

// OddParityDecode strips and validates the Teletext odd-parity bit.
func OddParityDecode(raw byte) (value byte, ok bool) {
	return raw & 0x7f, bits.OnesCount8(raw)%2 == 1
}
