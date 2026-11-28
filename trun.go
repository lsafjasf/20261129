package fmp4

import (
	"encoding/binary"
	"math"
)

func parseTRUN(data []byte, b box, track *trackFragment) *ValidationError {
	if b.payloadSize < 8 {
		return newError(ErrMalformedBox, b.start, "trun payload is too short")
	}
	flags := binary.BigEndian.Uint32(data[b.payloadOff:b.payloadOff+4]) & 0x00ffffff
	count := binary.BigEndian.Uint32(data[b.payloadOff+4 : b.payloadOff+8])
	cursor := b.payloadOff + 8

	if flags&trunDataOffset != 0 {
		if !hasBytes(cursor, 4, b.end) {
			return newError(ErrMalformedBox, b.start, "trun data_offset is truncated")
		}
		cursor += 4
	}
	if flags&trunFirstSampleFlag != 0 {
		if !hasBytes(cursor, 4, b.end) {
			return newError(ErrMalformedBox, b.start, "trun first_sample_flags is truncated")
		}
		cursor += 4
	}

	recordSize := 0
	for _, field := range []struct {
		flag uint32
		size int
	}{
		{trunSampleDuration, 4},
		{trunSampleSize, 4},
		{trunSampleFlags, 4},
		{trunSampleCTO, 4},
	} {
		if flags&field.flag != 0 {
			recordSize += field.size
		}
	}
	if recordSize > 0 && uint64(count) > uint64(b.end-cursor)/uint64(recordSize) {
		return newError(ErrMalformedBox, b.start,
			"trun declares %d samples but its sample table is truncated", count)
	}

	if recordSize == 0 {
		return addDefaultSamples(track, count, b.start)
	}

	var bytes uint64
	var duration uint64
	for i := uint32(0); i < count; i++ {
		sampleSize := uint64(track.defaultSampleSize)
		sampleDuration := uint64(track.defaultSampleDuration)
		if flags&trunSampleDuration != 0 {
			sampleDuration = uint64(binary.BigEndian.Uint32(data[cursor : cursor+4]))
			cursor += 4
		}
		if flags&trunSampleSize != 0 {
			sampleSize = uint64(binary.BigEndian.Uint32(data[cursor : cursor+4]))
			cursor += 4
		}
		if flags&trunSampleFlags != 0 {
			cursor += 4
		}
		if flags&trunSampleCTO != 0 {
			cursor += 4
		}
		if err := addUint64(&bytes, sampleSize, b.start); err != nil {
			return err
		}
		if err := addUint64(&duration, sampleDuration, b.start); err != nil {
			return err
		}
	}
	return commitSamples(track, uint64(count), bytes, duration, b.start)
}

func addDefaultSamples(track *trackFragment, count uint32, off int) *ValidationError {
	bytes, err := mulUint64(uint64(count), uint64(track.defaultSampleSize), off)
	if err != nil {
		return err
	}
	duration, err := mulUint64(uint64(count), uint64(track.defaultSampleDuration), off)
	if err != nil {
		return err
	}
	return commitSamples(track, uint64(count), bytes, duration, off)
}

func commitSamples(track *trackFragment, count, bytes, duration uint64, off int) *ValidationError {
	if err := addUint64(&track.sampleCount, count, off); err != nil {
		return err
	}
	if err := addUint64(&track.sampleBytes, bytes, off); err != nil {
		return err
	}
	if err := addUint64(&track.duration, duration, off); err != nil {
		return err
	}
	return nil
}

func hasBytes(cursor, size, end int) bool {
	return cursor >= 0 && size >= 0 && cursor <= end && end-cursor >= size
}

func addUint64(dst *uint64, value uint64, off int) *ValidationError {
	if math.MaxUint64-*dst < value {
		return newError(ErrMalformedBox, off, "sample totals overflow uint64")
	}
	*dst += value
	return nil
}

func mulUint64(a, b uint64, off int) (uint64, *ValidationError) {
	if a != 0 && b > math.MaxUint64/a {
		return 0, newError(ErrMalformedBox, off, "sample totals overflow uint64")
	}
	return a * b, nil
}
