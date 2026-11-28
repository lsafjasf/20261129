package fmp4

import (
	"encoding/binary"
	"fmt"
)

const (
	boxHeaderSize  = 8
	largeBoxHeader = 16
)

type box struct {
	typ         string
	start       int
	payloadOff  int
	payloadSize uint64
	end         int
}

func readBox(data []byte, off int) (box, *ValidationError) {
	if off < 0 || off > len(data) {
		return box{}, newError(ErrMalformedBox, off, "box offset outside input")
	}
	if len(data)-off < boxHeaderSize {
		return box{}, truncatedBoxError(off, "header", len(data)-off)
	}

	size32 := binary.BigEndian.Uint32(data[off : off+4])
	typ := string(data[off+4 : off+8])
	header := boxHeaderSize
	payloadSize := uint64(size32)
	if size32 == 0 {
		payloadSize = uint64(len(data) - off - boxHeaderSize)
	} else if size32 == 1 {
		if len(data)-off < largeBoxHeader {
			return box{}, truncatedBoxError(off, typ, largeBoxHeader)
		}
		payloadSize = binary.BigEndian.Uint64(data[off+8 : off+16])
		header = largeBoxHeader
		if payloadSize < largeBoxHeader {
			return box{}, newError(ErrMalformedBox, off,
				"box %q has invalid large size %d", typ, payloadSize)
		}
		payloadSize -= largeBoxHeader
	} else {
		if payloadSize < boxHeaderSize {
			return box{}, newError(ErrMalformedBox, off,
				"box %q has invalid size %d", typ, payloadSize)
		}
		payloadSize -= boxHeaderSize
	}

	if payloadSize > uint64(len(data)-off-header) {
		return box{}, truncatedBoxError(off, typ, len(data)-off)
	}
	end := off + header + int(payloadSize)
	return box{
		typ:         typ,
		start:       off,
		payloadOff:  off + header,
		payloadSize: payloadSize,
		end:         end,
	}, nil
}

func newError(kind ErrorKind, off int, format string, args ...any) *ValidationError {
	return &ValidationError{
		Kind:    kind,
		Offset:  off,
		Message: fmt.Sprintf(format, args...),
	}
}

func truncatedBoxError(off int, typ string, available int) *ValidationError {
	if typ == "mdat" {
		return newError(ErrTruncatedMDAT, off,
			"mdat at offset %d is truncated: only %d bytes available", off, available)
	}
	return newError(ErrTruncatedBox, off,
		"box %q at offset %d is truncated: only %d bytes available", typ, off, available)
}
