package av1

type testBitWriter struct {
	data []byte
	bit  int
}

func (w *testBitWriter) write(value uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.bit&7 == 0 {
			w.data = append(w.data, 0)
		}
		if value&(1<<i) != 0 {
			w.data[len(w.data)-1] |= 1 << (7 - (w.bit & 7))
		}
		w.bit++
	}
}

func (w *testBitWriter) flag(v bool) {
	if v {
		w.write(1, 1)
	} else {
		w.write(0, 1)
	}
}

func testSequenceHeader(maxWidth, maxHeight int) []byte {
	w := &testBitWriter{}
	w.write(0, 3) // profile 0
	w.flag(false) // still_picture
	w.flag(false) // reduced_still_picture_header
	w.flag(false) // timing_info_present_flag
	w.flag(false) // initial_display_delay_present_flag
	w.write(0, 5) // operating_points_cnt_minus_1
	w.write(0, 12)
	w.write(0, 5)
	w.write(7, 4) // frame_width_bits_minus_1
	w.write(7, 4) // frame_height_bits_minus_1
	w.write(uint32(maxWidth-1), 8)
	w.write(uint32(maxHeight-1), 8)
	w.flag(false) // frame_id_numbers_present_flag
	w.flag(false) // use_128x128_superblock
	w.flag(false) // enable_filter_intra
	w.flag(false) // enable_intra_edge_filter
	w.flag(false) // enable_interintra_compound
	w.flag(false) // enable_masked_compound
	w.flag(false) // enable_warped_motion
	w.flag(false) // enable_dual_filter
	w.flag(false) // enable_order_hint
	w.flag(false) // seq_choose_screen_content_tools
	w.flag(false) // seq_force_screen_content_tools
	w.flag(false) // enable_superres
	w.flag(false) // enable_cdef
	w.flag(false) // enable_restoration
	return w.data
}

func testFrameHeader(frameType FrameType, show bool, override bool, width, height int) []byte {
	w := &testBitWriter{}
	w.flag(false) // show_existing_frame
	w.write(uint32(frameType), 2)
	w.flag(show)
	if frameType != FrameKey || !show {
		w.flag(false) // error_resilient_mode
	}
	w.flag(false) // disable_cdf_update
	w.flag(override)
	if frameType == FrameInter {
		w.write(0, 3) // primary_ref_frame
		w.write(0, 8) // refresh_frame_flags
		for i := 0; i < 7; i++ {
			w.write(0, 3) // ref_frame_idx
		}
		if override {
			for i := 0; i < 7; i++ {
				w.flag(false) // found_ref
			}
			w.write(uint32(width-1), 8)
			w.write(uint32(height-1), 8)
			w.flag(false) // render_and_frame_size_different
			return w.data
		}
	}
	if frameType == FrameKey && !show {
		w.write(0, 8) // refresh_frame_flags
	}
	if override {
		w.write(uint32(width-1), 8)
		w.write(uint32(height-1), 8)
	}
	w.flag(false) // render_and_frame_size_different
	return w.data
}

func testShowExistingHeader(slot uint8) []byte {
	w := &testBitWriter{}
	w.flag(true)
	w.write(uint32(slot), 3)
	return w.data
}

func testInterFromRefHeader() []byte {
	w := &testBitWriter{}
	w.flag(false) // show_existing_frame
	w.write(uint32(FrameInter), 2)
	w.flag(true)  // show_frame
	w.flag(false) // error_resilient_mode
	w.flag(false) // disable_cdf_update
	w.flag(true)  // frame_size_override_flag
	w.write(0, 3) // primary_ref_frame
	w.write(0, 8) // refresh_frame_flags
	for i := 0; i < 7; i++ {
		w.write(0, 3) // ref_frame_idx
	}
	w.flag(true) // found_ref: use slot 0 dimensions
	return w.data
}

func testOBU(obuType OBUType, payload []byte) []byte {
	out := []byte{byte(obuType<<3) | 0x02}
	n := uint64(len(payload))
	for {
		b := byte(n & 0x7f)
		n >>= 7
		if n != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			break
		}
	}
	return append(out, payload...)
}

func testTU(parts ...[]byte) []byte {
	out := []byte{0x12, 0x00} // temporal delimiter
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}
