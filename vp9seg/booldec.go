package vp9seg

import "errors"

// ErrBoolMarker is returned when the bool decoder initialisation marker bit
// is not zero, indicating the compressed data is not a valid bool-coded chunk.
var ErrBoolMarker = errors.New("vp9seg: invalid bool decoder marker bit")

// BoolDecoder decodes the boolean-arithmetic-coded portion of a VP9 frame
// (compressed header and tile data), as defined in section 9.2 of the VP9
// bitstream specification. Segment IDs inside the mode info are coded with
// this decoder, not with the literal bit reader.
type BoolDecoder struct {
	data     []byte
	pos      int
	value    uint32 // low 16 bits are significant
	range_   uint32 // 128..255
	bitCount int
}

// NewBoolDecoder initialises a decoder over a compressed data chunk and
// verifies the leading marker bit.
func NewBoolDecoder(data []byte) (*BoolDecoder, error) {
	d := &BoolDecoder{data: data, range_: 255}
	if len(data) >= 2 {
		d.value = uint32(data[0])<<8 | uint32(data[1])
		d.pos = 2
	} else if len(data) == 1 {
		d.value = uint32(data[0]) << 8
		d.pos = 1
	}
	if d.Bool(128) != 0 {
		return nil, ErrBoolMarker
	}
	return d, nil
}

// Bool decodes one bit with the given probability (0..255, where 128 is an
// even split).
func (d *BoolDecoder) Bool(prob uint8) int {
	split := 1 + (((d.range_ - 1) * uint32(prob)) >> 8)
	bigSplit := split << 8
	bit := 0
	if d.value >= bigSplit {
		d.range_ -= split
		d.value -= bigSplit
		bit = 1
	} else {
		d.range_ = split
	}
	for d.range_ < 128 {
		d.range_ <<= 1
		d.value <<= 1
		d.bitCount++
		if d.bitCount == 8 {
			d.bitCount = 0
			if d.pos < len(d.data) {
				d.value |= uint32(d.data[d.pos])
				d.pos++
			}
		}
	}
	return bit
}

// Literal decodes an n-bit unsigned integer using an even probability for
// each bit, MSB first.
func (d *BoolDecoder) Literal(n int) int {
	v := 0
	for i := 0; i < n; i++ {
		v = v<<1 | d.Bool(128)
	}
	return v
}

// Tree decodes a symbol using a VP9 token tree. tree holds node indices in
// the libvpx/spec layout (positive values are interior node offsets,
// non-positive values encode leaf symbols as -id); probs holds one
// probability per interior node.
func (d *BoolDecoder) Tree(tree []int8, probs []uint8) int {
	i := 0
	for {
		i = int(tree[i+d.Bool(probs[i>>1])])
		if i <= 0 {
			return -i
		}
	}
}

// segmentTree is the VP9 segment ID tree (vp9_segment_tree): a balanced
// tree over the 8 segment IDs using 3 probabilities.
var segmentTree = []int8{
	2, 4,
	6, 8,
	10, 12,
	0, -1,
	-2, -3,
	-4, -5,
	-6, -7,
}
