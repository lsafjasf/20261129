package testutil

import "fmt"

// CueOptions describes a synthetic SCTE-35 cue for tests.
type CueOptions struct {
	CommandType          byte
	EventID              uint32
	PTS                  *uint64
	PTSAdjustment        uint64
	Duration             *uint64
	SegmentationID       *uint32
	SegmentationDuration *uint64
	SegmentationType     byte
}

// BuildCue returns a complete, CRC-valid splice_info_section.
func BuildCue(options CueOptions) []byte {
	commandType := options.CommandType
	if commandType == 0 {
		commandType = 0x05
	}
	command := buildCommand(options, commandType)
	descriptors := buildDescriptors(options)

	writer := &bitWriter{}
	writer.writeBits(0xFC, 8)
	writer.writeBits(0, 1) // section_syntax_indicator
	writer.writeBits(0, 1) // private_indicator
	writer.writeBits(3, 2) // sap_type
	sectionLengthAt := writer.bit
	writer.writeBits(0, 12)
	writer.writeBits(0, 8) // protocol_version
	writer.writeBits(0, 1) // encrypted_packet
	writer.writeBits(0, 6) // encryption_algorithm
	writer.writeBits(options.PTSAdjustment%(uint64(1)<<33), 33)
	writer.writeBits(0, 8) // cw_index
	writer.writeBits(0x0FFF, 12)
	commandLengthAt := writer.bit
	writer.writeBits(0, 12)
	writer.writeBits(uint64(commandType), 8)
	writer.writeBytes(command)
	descriptorLengthAt := writer.bit
	writer.writeBits(0, 16)
	writer.writeBytes(descriptors)
	writer.writeBits(0, 32) // CRC placeholder

	data := writer.bytes()
	writer.patchBits(sectionLengthAt, 12, uint64(len(data)-3))
	writer.patchBits(commandLengthAt, 12, uint64(len(command)))
	writer.patchBits(descriptorLengthAt, 16, uint64(len(descriptors)))
	crc := crc32MPEG(data[:len(data)-4])
	data[len(data)-4] = byte(crc >> 24)
	data[len(data)-3] = byte(crc >> 16)
	data[len(data)-2] = byte(crc >> 8)
	data[len(data)-1] = byte(crc)
	return data
}

func buildCommand(options CueOptions, commandType byte) []byte {
	writer := &bitWriter{}
	switch commandType {
	case 0x05:
		writer.writeBits(uint64(options.EventID), 32)
		writer.writeBits(0, 1) // splice_event_cancel_indicator
		writer.writeBits(0x7F, 7)
		writer.writeBits(1, 1) // out_of_network_indicator
		writer.writeBits(1, 1) // program_splice_flag
		if options.Duration != nil {
			writer.writeBits(1, 1)
		} else {
			writer.writeBits(0, 1)
		}
		writer.writeBits(0, 1) // splice_immediate_flag
		writer.writeBits(0x0F, 4)
		writeSpliceTime(writer, options.PTS)
		if options.Duration != nil {
			writer.writeBits(1, 1) // auto_return
			writer.writeBits(0x3F, 6)
			writer.writeBits(*options.Duration%(uint64(1)<<33), 33)
		}
		writer.writeBits(0x1234, 16) // unique_program_id
		writer.writeBits(1, 8)       // avail_num
		writer.writeBits(1, 8)       // avails_expected
	case 0x06:
		writeSpliceTime(writer, options.PTS)
	}
	return writer.bytes()
}

func writeSpliceTime(writer *bitWriter, pts *uint64) {
	if pts == nil {
		writer.writeBits(0, 1)
		writer.writeBits(0x7F, 7)
		return
	}
	writer.writeBits(1, 1)
	writer.writeBits(0x3F, 6)
	writer.writeBits(*pts%(uint64(1)<<33), 33)
}

func buildDescriptors(options CueOptions) []byte {
	if options.SegmentationID == nil {
		return nil
	}
	writer := &bitWriter{}
	writer.writeBits(uint64(*options.SegmentationID), 32)
	writer.writeBits(0, 1) // segmentation_event_cancel_indicator
	writer.writeBits(0x7F, 7)
	writer.writeBits(1, 1) // program_segmentation_flag
	if options.SegmentationDuration != nil {
		writer.writeBits(1, 1)
	} else {
		writer.writeBits(0, 1)
	}
	writer.writeBits(1, 1) // delivery_not_restricted_flag
	writer.writeBits(0x1F, 5)
	if options.SegmentationDuration != nil {
		writer.writeBits(*options.SegmentationDuration%(uint64(1)<<40), 40)
	}
	writer.writeBits(0, 8) // segmentation_upid_type
	writer.writeBits(0, 8) // segmentation_upid_length
	writer.writeBits(uint64(options.SegmentationType), 8)
	writer.writeBits(1, 8) // segment_num
	writer.writeBits(1, 8) // segments_expected
	if options.SegmentationType == 0x34 || options.SegmentationType == 0x36 ||
		options.SegmentationType == 0x38 || options.SegmentationType == 0x3A {
		writer.writeBits(1, 8)
		writer.writeBits(1, 8)
	}
	payload := writer.bytes()
	return append([]byte{0x02, byte(len(payload))}, payload...)
}

type bitWriter struct {
	data []byte
	bit  int
}

func (w *bitWriter) writeBits(value uint64, count int) {
	for i := count - 1; i >= 0; i-- {
		byteIndex := w.bit / 8
		if byteIndex >= len(w.data) {
			w.data = append(w.data, 0)
		}
		if (value>>i)&1 == 1 {
			w.data[byteIndex] |= 1 << (7 - (w.bit % 8))
		}
		w.bit++
	}
}

func (w *bitWriter) writeBytes(value []byte) {
	if w.bit%8 != 0 {
		panic("unaligned byte write")
	}
	w.data = append(w.data, value...)
	w.bit += len(value) * 8
}

func (w *bitWriter) patchBits(at, count int, value uint64) {
	for i := 0; i < count; i++ {
		position := at + i
		mask := byte(1 << (7 - (position % 8)))
		bit := (value >> (count - 1 - i)) & 1
		if bit == 1 {
			w.data[position/8] |= mask
		} else {
			w.data[position/8] &^= mask
		}
	}
}

func (w *bitWriter) bytes() []byte {
	if w.bit%8 != 0 {
		panic(fmt.Sprintf("cue bitstream is not byte-aligned: %d bits", w.bit))
	}
	return w.data
}

func crc32MPEG(data []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, value := range data {
		crc ^= uint32(value) << 24
		for range 8 {
			if crc&0x80000000 != 0 {
				crc = (crc << 1) ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
