package hevcau

import "fmt"

func validateAccessUnit(au *AccessUnit, nals []*NALUnit) []Issue {
	var issues []Issue
	add := func(kind string, n *NALUnit, msg string) {
		idx := -1
		if n != nil {
			idx = n.Index
		}
		issues = append(issues, Issue{Kind: kind, NALIndex: idx, Message: msg})
	}

	var vcl []*NALUnit
	for _, n := range nals {
		if n.IsVCL() {
			vcl = append(vcl, n)
		}
	}
	if len(vcl) == 0 {
		return issues
	}
	if hasMultipleLayers(vcl) {
		add("multi-layer-unsupported", nil,
			"access unit contains more than one nuh_layer_id; reordering across layers is not attempted")
		return issues
	}

	firstCount := 0
	for i, n := range vcl {
		h := n.Slice
		if h == nil {
			add("missing-slice-header", n, "slice header could not be decoded")
			continue
		}
		if h.First {
			firstCount++
			if i != 0 {
				add("first-slice-out-of-position", n,
					"first_slice_segment_in_pic_flag=1 segment is not the first VCL NAL in the access unit")
			}
			if h.Address != 0 {
				add("first-slice-address", n,
					"first_slice_segment_in_pic_flag=1 requires slice_segment_address 0")
			}
			if h.Dependent {
				add("first-slice-dependent", n, "the first slice segment must not be dependent")
			}
		}
		if !h.Complete {
			add("incomplete-slice-header", n,
				"slice_segment_address or dependent_slice_segment_flag could not be decoded")
		}
	}
	if firstCount == 0 {
		add("missing-first-slice", nil,
			"access unit contains slice segments but none has first_slice_segment_in_pic_flag=1")
	}

	var lastIndependent *NALUnit
	havePrevious := false
	var previousAddress uint32
	for _, n := range vcl {
		h := n.Slice
		if h == nil || !h.Complete {
			continue
		}

		if h.PicSizeInCtbsY > 0 && h.Address >= h.PicSizeInCtbsY {
			add("address-out-of-range", n, fmt.Sprintf(
				"slice_segment_address %d is outside the picture (%d CTBs)",
				h.Address, h.PicSizeInCtbsY))
		}

		if havePrevious {
			switch {
			case h.Address < previousAddress:
				kind := "address-out-of-order"
				msg := fmt.Sprintf(
					"slice_segment_address decreased from %d to %d", previousAddress, h.Address)
				if h.Dependent {
					kind = "dependent-out-of-order"
					msg = fmt.Sprintf(
						"dependent slice segment at CTB %d follows address %d; its inherited slice state is applied after a later slice segment",
						h.Address, previousAddress)
				}
				add(kind, n, msg)
			case h.Address == previousAddress:
				add("duplicate-address", n, fmt.Sprintf(
					"duplicate slice_segment_address %d", h.Address))
			}
		} else {
			if !h.First {
				add("missing-picture-start", n,
					"first slice segment in the access unit does not have first_slice_segment_in_pic_flag=1")
			}
			if h.Address != 0 {
				add("first-slice-address", n,
					"the first slice segment of a picture must start at slice_segment_address 0")
			}
		}
		havePrevious = true
		previousAddress = h.Address

		if h.Dependent {
			if lastIndependent == nil {
				add("dependent-without-independent", n,
					"dependent slice segment has no preceding independent slice segment in the access unit")
			} else if h.PPSID != lastIndependent.Slice.PPSID {
				add("dependent-pps-mismatch", n, fmt.Sprintf(
					"dependent slice segment uses PPS %d but its preceding independent segment (NAL #%d) uses PPS %d",
					h.PPSID, lastIndependent.Index, lastIndependent.Slice.PPSID))
			}
		} else {
			lastIndependent = n
		}
	}
	return issues
}

func (s *Stream) OrderedNALs() []*NALUnit {
	var out []*NALUnit
	for _, au := range s.AUs {
		out = append(out, au.Ordered...)
	}
	return out
}

func (s *Stream) AllChanged() bool {
	for _, au := range s.AUs {
		if au.Changed {
			return true
		}
	}
	return false
}

func (s *Stream) AfterIssues() []Issue {
	var out []Issue
	for _, au := range s.AUs {
		out = append(out, au.AfterIssues...)
	}
	return out
}
