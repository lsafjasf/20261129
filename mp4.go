package byterange

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sort"
)

// Box is a top-level ISO BMFF box. Start includes the box header. PayloadStart
// identifies the byte immediately after the header.
type Box struct {
	Type         string `json:"type"`
	Start        uint64 `json:"start"`
	Size         uint64 `json:"size"`
	HeaderSize   uint64 `json:"header_size"`
	PayloadStart uint64 `json:"payload_start"`
	PayloadSize  uint64 `json:"payload_size"`
}

func (b Box) End() uint64 {
	return b.Start + b.Size
}

// ParseBoxes scans top-level ISO BMFF boxes from r. size is the resource size
// in bytes. Nested boxes are intentionally not interpreted.
func ParseBoxes(r io.ReaderAt, size uint64) ([]Box, error) {
	if r == nil {
		return nil, fmt.Errorf("nil media reader")
	}
	if size > math.MaxInt64 {
		return nil, fmt.Errorf("resource is too large for io.ReaderAt")
	}
	boxes := make([]Box, 0)
	for pos := uint64(0); pos < size; {
		remaining := size - pos
		if remaining < 8 {
			return nil, fmt.Errorf("truncated box header at offset %d (%d trailing bytes)", pos, remaining)
		}
		var head [16]byte
		if err := readAtFull(r, head[:8], int64(pos)); err != nil {
			return nil, fmt.Errorf("read box header at offset %d: %w", pos, err)
		}
		size32 := binary.BigEndian.Uint32(head[:4])
		typ := string(head[4:8])
		headerSize := uint64(8)
		boxSize := uint64(size32)
		switch size32 {
		case 0:
			boxSize = remaining
		case 1:
			headerSize = 16
			if remaining < headerSize {
				return nil, fmt.Errorf("truncated largesize box header at offset %d", pos)
			}
			if err := readAtFull(r, head[8:16], int64(pos+8)); err != nil {
				return nil, fmt.Errorf("read largesize at offset %d: %w", pos, err)
			}
			boxSize = binary.BigEndian.Uint64(head[8:16])
			if boxSize < headerSize {
				return nil, fmt.Errorf("invalid largesize %d for %q at offset %d", boxSize, typ, pos)
			}
		default:
			if boxSize < headerSize {
				return nil, fmt.Errorf("invalid size %d for %q at offset %d", boxSize, typ, pos)
			}
		}
		if boxSize > remaining {
			return nil, fmt.Errorf("box %q at offset %d ends at %d, beyond resource size %d", typ, pos, pos+boxSize, size)
		}
		boxes = append(boxes, Box{
			Type: typ, Start: pos, Size: boxSize, HeaderSize: headerSize,
			PayloadStart: pos + headerSize, PayloadSize: boxSize - headerSize,
		})
		if boxSize == 0 {
			break
		}
		pos += boxSize
	}
	return boxes, nil
}

// ParseBoxesBytes is a convenience wrapper around ParseBoxes.
func ParseBoxesBytes(data []byte) ([]Box, error) {
	return ParseBoxes(bytes.NewReader(data), uint64(len(data)))
}

func readAtFull(r io.ReaderAt, dst []byte, off int64) error {
	n, err := r.ReadAt(dst, off)
	if n == len(dst) {
		return nil
	}
	if err == nil {
		err = io.ErrUnexpectedEOF
	}
	return err
}

// BoxMatch describes the part of a byte range that intersects a box.
// Complete is true when the range covers the entire box.
type BoxMatch struct {
	Box
	OverlapStart uint64 `json:"overlap_start"`
	OverlapEnd   uint64 `json:"overlap_end"`
	Complete     bool   `json:"complete"`
}

// BoxesInRange returns all boxes intersecting r, including moof and mdat
// positions needed to interpret a CMAF subfragment. boxes must be sorted by
// Start, as returned by ParseBoxes.
func BoxesInRange(r ByteRange, boxes []Box) ([]BoxMatch, error) {
	end, err := r.End()
	if err != nil {
		return nil, err
	}
	matches := make([]BoxMatch, 0, 2)
	first := sort.Search(len(boxes), func(i int) bool {
		return boxes[i].End() > r.Offset
	})
	for _, box := range boxes[first:] {
		boxEnd := box.End()
		if box.Start >= end {
			break
		}
		overlapStart := max(box.Start, r.Offset)
		overlapEnd := min(boxEnd, end)
		matches = append(matches, BoxMatch{
			Box: box, OverlapStart: overlapStart, OverlapEnd: overlapEnd,
			Complete: overlapStart == box.Start && overlapEnd == boxEnd,
		})
	}
	return matches, nil
}

// Fragment is a top-level moof plus its following mdat box(es). Prefix holds
// contiguous styp/emsg/prft boxes immediately before moof that belong to the
// same CMAF fragment.
type Fragment struct {
	Index  int    `json:"index"`
	Start  uint64 `json:"start"`
	End    uint64 `json:"end"`
	Moof   Box    `json:"moof"`
	Mdats  []Box  `json:"mdats"`
	Prefix []Box  `json:"prefix,omitempty"`
}

// BuildFragments derives CMAF fragment spans from top-level boxes. A fragment
// starts at its moof (or contiguous styp/emsg/prft preceding it) and ends at
// the last mdat before the next moof.
func BuildFragments(boxes []Box) []Fragment {
	fragments := make([]Fragment, 0)
	for i := 0; i < len(boxes); i++ {
		if boxes[i].Type != "moof" {
			continue
		}
		frag := Fragment{Index: len(fragments), Start: boxes[i].Start, Moof: boxes[i]}
		for j := i - 1; j >= 0; j-- {
			b := boxes[j]
			if b.Type == "styp" || b.Type == "emsg" || b.Type == "prft" {
				frag.Prefix = append([]Box{b}, frag.Prefix...)
				frag.Start = b.Start
				continue
			}
			break
		}
		for j := i + 1; j < len(boxes) && boxes[j].Type != "moof"; j++ {
			if boxes[j].Type == "mdat" {
				frag.Mdats = append(frag.Mdats, boxes[j])
			}
		}
		if len(frag.Mdats) == 0 {
			frag.End = frag.Moof.End()
		} else {
			frag.End = frag.Mdats[len(frag.Mdats)-1].End()
		}
		fragments = append(fragments, frag)
	}
	return fragments
}

// HasMoofMdat reports whether a range touches both a moof and an mdat.
func HasMoofMdat(matches []BoxMatch) (moof, mdat bool) {
	for _, match := range matches {
		switch match.Type {
		case "moof":
			moof = true
		case "mdat":
			mdat = true
		}
	}
	return moof, mdat
}
