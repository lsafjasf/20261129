package hevcau

import (
	"encoding/binary"
	"math/bits"
	"testing"
)

type bitWriter struct {
	data  []byte
	nbits int
}

func (w *bitWriter) writeBits(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.nbits%8 == 0 {
			w.data = append(w.data, 0)
		}
		if (v>>uint(i))&1 != 0 {
			w.data[len(w.data)-1] |= 1 << uint(7-w.nbits%8)
		}
		w.nbits++
	}
}

func (w *bitWriter) writeUE(v uint32) {
	codeNum := uint64(v) + 1
	leading := bits.Len64(codeNum) - 1
	w.writeBits(0, leading)
	w.writeBits(codeNum, leading+1)
}

func (w *bitWriter) writeSE(v int32) {
	if v <= 0 {
		w.writeUE(uint32(-v * 2))
		return
	}
	w.writeUE(uint32(v*2 - 1))
}

func (w *bitWriter) finish() []byte {
	w.writeBits(1, 1)
	return append([]byte(nil), w.data...)
}

func makeSPS(width, height, ctbLog2 uint32) []byte {
	w := &bitWriter{}
	w.writeBits(0, 4) // sps_video_parameter_set_id
	w.writeBits(0, 3) // sps_max_sub_layers_minus1
	w.writeBits(1, 1) // sps_temporal_id_nesting_flag

	w.writeBits(0, 2) // general_profile_space
	w.writeBits(0, 1) // general_tier_flag
	w.writeBits(1, 5) // general_profile_idc: Main
	for i := 0; i < 32; i++ {
		w.writeBits(0, 1) // general_profile_compatibility_flag
	}
	w.writeBits(0, 4)  // source/constraint flags
	w.writeBits(0, 43) // non-profile-specific constraint bits
	w.writeBits(0, 1)  // general_inbld_flag
	w.writeBits(93, 8) // general_level_idc

	w.writeUE(0) // sps_seq_parameter_set_id
	w.writeUE(1) // chroma_format_idc: 4:2:0
	w.writeUE(width)
	w.writeUE(height)
	w.writeBits(0, 1) // conformance_window_flag
	w.writeUE(0)      // bit_depth_luma_minus8
	w.writeUE(0)      // bit_depth_chroma_minus8
	w.writeUE(0)      // log2_max_pic_order_cnt_lsb_minus4
	w.writeBits(1, 1) // sps_sub_layer_ordering_info_present_flag
	w.writeUE(0)
	w.writeUE(0)
	w.writeUE(0)
	w.writeUE(0)                   // log2_min_luma_coding_block_size_minus3
	w.writeUE(uint32(ctbLog2 - 3)) // log2_diff_max_min_luma_coding_block_size
	rbsp := w.finish()

	return nalWithHeader(nalTypeSPS, rbsp)
}

func makePPS(ppsID, spsID uint32, dependentEnabled bool) []byte {
	w := &bitWriter{}
	w.writeUE(ppsID)
	w.writeUE(spsID)
	w.writeBits(boolBit(dependentEnabled), 1)
	w.writeBits(0, 1) // output_flag_present_flag
	w.writeBits(0, 3) // num_extra_slice_header_bits
	return nalWithHeader(nalTypePPS, w.finish())
}

func makeSlice(typ uint8, ppsID uint32, first, dependent bool, address uint32, addressBits int) []byte {
	w := &bitWriter{}
	w.writeBits(boolBit(first), 1)
	if typ >= 16 && typ <= 23 {
		w.writeBits(0, 1) // no_output_of_prior_pics_flag
	}
	w.writeUE(ppsID)
	if !first {
		w.writeBits(boolBit(dependent), 1)
		w.writeBits(uint64(address), addressBits)
	}
	return nalWithHeader(typ, w.finish())
}

func nalWithHeader(typ uint8, rbsp []byte) []byte {
	raw := append([]byte{typ << 1, 1}, ebspFromRBSP(rbsp)...)
	return raw
}

func ebspFromRBSP(rbsp []byte) []byte {
	out := make([]byte, 0, len(rbsp)+4)
	zeroCount := 0
	for _, b := range rbsp {
		if zeroCount >= 2 && b <= 0x03 {
			out = append(out, 0x03)
			zeroCount = 0
		}
		out = append(out, b)
		if b == 0 {
			zeroCount++
		} else {
			zeroCount = 0
		}
	}
	return out
}

func boolBit(v bool) uint64 {
	if v {
		return 1
	}
	return 0
}

func annexB(nals ...[]byte) []byte {
	var out []byte
	for _, n := range nals {
		out = append(out, 0, 0, 0, 1)
		out = append(out, n...)
	}
	return out
}

func lengthPrefixed(lengthSize int, nals ...[]byte) []byte {
	var out []byte
	for _, n := range nals {
		var length []byte
		switch lengthSize {
		case 1:
			length = []byte{byte(len(n))}
		case 2:
			length = make([]byte, 2)
			binary.BigEndian.PutUint16(length, uint16(len(n)))
		case 3:
			length = []byte{byte(len(n) >> 16), byte(len(n) >> 8), byte(len(n))}
		case 4:
			length = make([]byte, 4)
			binary.BigEndian.PutUint32(length, uint32(len(n)))
		}
		out = append(out, length...)
		out = append(out, n...)
	}
	return out
}

func mustAnalyze(t *testing.T, data []byte) *Stream {
	t.Helper()
	s, err := Analyze(data, Options{Framing: FramingAuto, LengthSize: 4})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return s
}
