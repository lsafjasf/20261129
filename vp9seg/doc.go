// Package vp9seg parses VP9 segmentation state from frame headers and
// reconstructs per-block quantizer indices, using only the Go standard
// library.
//
// VP9 divides each frame into up to 8 segments. Every 8x8 mode-info block
// carries a segment ID, and the frame header attaches features (alternate
// quantizer, alternate loop filter, reference restriction, skip) to each
// segment. The effective quantizer of a block is therefore:
//
//	QP = base_q_idx + delta   (delta mode, clamped to [0, 255])
//	QP = absolute value       (absolute mode)
//
// The segmentation map can be coded explicitly per frame, predicted
// temporally from the previous frame's map, or reused wholesale
// (segmentation_update_map = 0). The previous map is only meaningful while
// the decode context is continuous: a keyframe, an intra-only frame, an
// error-resilient frame or a resolution change invalidates it, and blocks
// must fall back to segment 0 rather than inheriting stale labels from an
// unrelated reference picture. Tracker implements these rules.
//
// Typical usage in a transcoder:
//
//	tr := vp9seg.NewTracker()
//	for each frame (in decode order) {
//		f, err := tr.ParseFrame(uncompressedHeaderBytes)
//		// while walking the tile mode info in raster order:
//		//   id := f.ReadSegmentID(boolDecoder, miRow, miCol)
//		// or, when the map is not updated this frame:
//		//   f.ReadSegmentID(nil, miRow, miCol)
//		qpMap := f.QPMap() // per-8x8-block quantizer indices
//		f.EndFrame()
//	}
package vp9seg
