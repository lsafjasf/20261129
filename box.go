package cmafswitch

import (
	"encoding/binary"
	"fmt"
)

type box struct {
	data         []byte
	typ          string
	start        int
	payloadStart int
	end          int
}

func readBoxAt(data []byte, off int) (box, error) {
	if off < 0 || off+8 > len(data) {
		return box{}, fmt.Errorf("box at offset %d has a truncated header", off)
	}

	size := binary.BigEndian.Uint32(data[off : off+4])
	typ := string(data[off+4 : off+8])
	headerSize := 8
	switch size {
	case 0:
		size = uint32(len(data) - off)
	case 1:
		if off+16 > len(data) {
			return box{}, fmt.Errorf("box %q at offset %d has a truncated 64-bit size", typ, off)
		}
		headerSize = 16
		large := binary.BigEndian.Uint64(data[off+8 : off+16])
		if large > uint64(len(data)-off) {
			return box{}, fmt.Errorf("box %q at offset %d overruns input", typ, off)
		}
		size = uint32(large)
	}
	if size < uint32(headerSize) {
		return box{}, fmt.Errorf("box %q at offset %d has invalid size %d", typ, off, size)
	}
	if uint64(size) > uint64(len(data)-off) {
		return box{}, fmt.Errorf("box %q at offset %d overruns input", typ, off)
	}

	return box{
		data:         data,
		typ:          typ,
		start:        off,
		payloadStart: off + headerSize,
		end:          off + int(size),
	}, nil
}

func (b box) payload() []byte {
	return b.data[b.payloadStart:b.end]
}

func (b box) children() ([]box, error) {
	var out []box
	for off := b.payloadStart; off < b.end; {
		child, err := readBoxAt(b.data, off)
		if err != nil {
			return nil, fmt.Errorf("in %q box at offset %d: %w", b.typ, b.start, err)
		}
		if child.end > b.end {
			return nil, fmt.Errorf("child %q at offset %d overruns parent %q", child.typ, child.start, b.typ)
		}
		out = append(out, child)
		off = child.end
	}
	return out, nil
}

func topLevelBoxes(data []byte) ([]box, error) {
	var out []box
	for off := 0; off < len(data); {
		b, err := readBoxAt(data, off)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
		off = b.end
	}
	return out, nil
}

func firstChild(parent box, typ string) (box, bool, error) {
	children, err := parent.children()
	if err != nil {
		return box{}, false, err
	}
	for _, child := range children {
		if child.typ == typ {
			return child, true, nil
		}
	}
	return box{}, false, nil
}

func requiredChild(parent box, typ string) (box, error) {
	child, ok, err := firstChild(parent, typ)
	if err != nil {
		return box{}, err
	}
	if !ok {
		return box{}, fmt.Errorf("box %q at offset %d is missing required child %q", parent.typ, parent.start, typ)
	}
	return child, nil
}
