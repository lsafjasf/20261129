package cenc

import (
	"fmt"
)

type encodedSampleInfo struct {
	IV         []byte
	Subsamples []Subsample
	Size       int
}

func sampleEncryptionInfo(file *File, moof, container *boxNode, params []EncryptionParams) ([]encodedSampleInfo, error) {
	var senc, saiz, saio *boxNode
	for _, child := range container.Children {
		switch child.Type {
		case "senc":
			senc = child
		case "saiz":
			saiz = child
		case "saio":
			saio = child
		}
	}
	var aux *saizInfo
	if saiz != nil {
		var err error
		aux, err = parseSaiz(saiz)
		if err != nil {
			return nil, err
		}
	}
	if senc != nil {
		infos, err := parseSenc(senc, params, aux)
		if err != nil {
			return nil, err
		}
		if saio != nil {
			verifySaio(file, moof, senc, saio)
		}
		if aux != nil {
			verifySaiz(file, aux, infos)
		}
		return infos, nil
	}
	if aux != nil && saio != nil {
		return parseAuxiliaryInfo(file, moof, aux, saio, params)
	}
	for _, param := range params {
		if param.IsProtected {
			return nil, fmt.Errorf("protected samples have no senc or saiz/saio")
		}
	}
	return make([]encodedSampleInfo, len(params)), nil
}

func verifySaio(file *File, moof, senc, saio *boxNode) {
	offsets, err := parseSaio(saio)
	if err != nil {
		file.Warnings = append(file.Warnings, err.Error())
		return
	}
	if len(offsets) == 0 {
		file.Warnings = append(file.Warnings, "saio has no offsets")
		return
	}
	auxStart := senc.Start + senc.Header + 8
	pointed := false
	for _, offset := range offsets {
		candidates := []int64{int64(offset), moof.Start + int64(offset)}
		for _, candidate := range candidates {
			if candidate == auxStart {
				pointed = true
			}
		}
	}
	if !pointed {
		file.Warnings = append(file.Warnings, fmt.Sprintf(
			"saio does not point to the senc sample-info start at offset %d", auxStart))
	}
}

func parseSenc(node *boxNode, params []EncryptionParams, aux *saizInfo) ([]encodedSampleInfo, error) {
	if len(node.Payload) < 8 {
		return nil, fmt.Errorf("truncated senc at offset %d", node.Start)
	}
	flags := uint32(node.Payload[1])<<16 | uint32(node.Payload[2])<<8 | uint32(node.Payload[3])
	useSubsamples := flags&0x000002 != 0
	c := newCursor(node.Payload[4:])
	count := c.u32()
	if c.err != nil {
		return nil, fmt.Errorf("senc at offset %d: %w", node.Start, c.err)
	}
	if int(count) != len(params) {
		return nil, fmt.Errorf("senc has %d samples, trun has %d", count, len(params))
	}
	if count > 10_000_000 {
		return nil, fmt.Errorf("senc sample count %d is unreasonable", count)
	}
	infos := make([]encodedSampleInfo, count)
	for i := range infos {
		start := c.off
		if params[i].IVSize > 0 {
			infos[i].IV = append([]byte(nil), c.bytes(int(params[i].IVSize))...)
		}
		hasSubsamples := useSubsamples
		if aux != nil && aux.SampleCount == uint32(len(params)) {
			expected := aux.Size(i)
			hasSubsamples = expected > int(params[i].IVSize)
		}
		if hasSubsamples {
			n := c.u16()
			for j := 0; j < int(n); j++ {
				infos[i].Subsamples = append(infos[i].Subsamples, Subsample{
					ClearBytes:     c.u16(),
					ProtectedBytes: c.u32(),
				})
			}
		}
		if c.err != nil {
			return nil, fmt.Errorf("senc sample %d: %w", i+1, c.err)
		}
		infos[i].Size = c.off - start
	}
	if c.err != nil {
		return nil, fmt.Errorf("senc at offset %d: %w", node.Start, c.err)
	}
	return infos, nil
}

func verifySaiz(file *File, aux *saizInfo, infos []encodedSampleInfo) {
	if aux.SampleCount != uint32(len(infos)) {
		file.Warnings = append(file.Warnings,
			fmt.Sprintf("saiz sample count %d does not match senc %d", aux.SampleCount, len(infos)))
		return
	}
	for i, info := range infos {
		expected := aux.Size(i)
		if expected != info.Size {
			file.Warnings = append(file.Warnings,
				fmt.Sprintf("saiz sample %d size %d does not match senc size %d", i+1, expected, info.Size))
		}
	}
}

type saizInfo struct {
	DefaultSize uint8
	SampleCount uint32
	Sizes       []uint8
}

func (s *saizInfo) Size(i int) int {
	if s.DefaultSize != 0 {
		return int(s.DefaultSize)
	}
	if i < len(s.Sizes) {
		return int(s.Sizes[i])
	}
	return 0
}

func parseSaiz(node *boxNode) (*saizInfo, error) {
	if len(node.Payload) < 9 {
		return nil, fmt.Errorf("truncated saiz at offset %d", node.Start)
	}
	flags := uint32(node.Payload[1])<<16 | uint32(node.Payload[2])<<8 | uint32(node.Payload[3])
	c := newCursor(node.Payload[4:])
	if flags&1 != 0 {
		c.u32()
		c.u32()
	}
	aux := &saizInfo{DefaultSize: c.u8(), SampleCount: c.u32()}
	if aux.SampleCount > 10_000_000 {
		return nil, fmt.Errorf("saiz sample count %d is unreasonable", aux.SampleCount)
	}
	if aux.DefaultSize == 0 {
		aux.Sizes = append([]byte(nil), c.bytes(int(aux.SampleCount))...)
	}
	if c.err != nil {
		return nil, fmt.Errorf("saiz at offset %d: %w", node.Start, c.err)
	}
	return aux, nil
}

func parseSaio(node *boxNode) ([]uint64, error) {
	if len(node.Payload) < 8 {
		return nil, fmt.Errorf("truncated saio at offset %d", node.Start)
	}
	version := node.Payload[0]
	flags := uint32(node.Payload[1])<<16 | uint32(node.Payload[2])<<8 | uint32(node.Payload[3])
	c := newCursor(node.Payload[4:])
	if flags&1 != 0 {
		c.u32()
		c.u32()
	}
	count := c.u32()
	if count > 10_000_000 {
		return nil, fmt.Errorf("saio entry count %d is unreasonable", count)
	}
	offsets := make([]uint64, 0, count)
	for i := uint32(0); i < count; i++ {
		if version == 0 {
			offsets = append(offsets, uint64(c.u32()))
		} else {
			offsets = append(offsets, c.u64())
		}
	}
	if c.err != nil {
		return nil, fmt.Errorf("saio at offset %d: %w", node.Start, c.err)
	}
	return offsets, nil
}

func parseAuxiliaryInfo(file *File, moof *boxNode, aux *saizInfo, saioNode *boxNode, params []EncryptionParams) ([]encodedSampleInfo, error) {
	offsets, err := parseSaio(saioNode)
	if err != nil {
		return nil, err
	}
	if aux.SampleCount != uint32(len(params)) {
		return nil, fmt.Errorf("saiz has %d samples, trun has %d", aux.SampleCount, len(params))
	}
	if len(offsets) == 0 {
		return nil, fmt.Errorf("saio has no offsets")
	}
	if len(offsets) > 1 {
		return nil, fmt.Errorf("multiple saio chunks are not supported")
	}
	if offsets[0] > uint64(1<<63-1) {
		return nil, fmt.Errorf("saio offset overflows int64")
	}
	absolute := int64(offsets[0])
	relative := absolute
	if moof.Start > 0 && offsets[0] <= uint64(1<<63-1-moof.Start) {
		relative = moof.Start + absolute
	}
	candidates := []int64{absolute, relative}
	if saioNode.in("traf") {
		candidates[0], candidates[1] = candidates[1], candidates[0]
	}
	var lastErr error
	seen := make(map[int64]bool)
	for _, start := range candidates {
		if start < 0 || seen[start] || start >= int64(len(file.Data)) {
			continue
		}
		seen[start] = true
		infos, err := parseAuxiliaryEntries(file.Data, start, aux, params)
		if err == nil {
			return infos, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return nil, fmt.Errorf("cannot parse auxiliary info: %w", lastErr)
	}
	return nil, fmt.Errorf("saio offset is outside the file")
}

func parseAuxiliaryEntries(data []byte, start int64, aux *saizInfo, params []EncryptionParams) ([]encodedSampleInfo, error) {
	infos := make([]encodedSampleInfo, len(params))
	pos := start
	for i, param := range params {
		size := aux.Size(i)
		if size < int(param.IVSize) || pos+int64(size) > int64(len(data)) {
			return nil, fmt.Errorf("sample %d auxiliary size %d is invalid", i+1, size)
		}
		entry := data[pos : pos+int64(size)]
		c := newCursor(entry)
		if param.IVSize > 0 {
			infos[i].IV = append([]byte(nil), c.bytes(int(param.IVSize))...)
		}
		if c.remaining() > 0 {
			n := c.u16()
			for j := 0; j < int(n); j++ {
				infos[i].Subsamples = append(infos[i].Subsamples, Subsample{
					ClearBytes:     c.u16(),
					ProtectedBytes: c.u32(),
				})
			}
		}
		if c.err != nil || c.remaining() != 0 {
			return nil, fmt.Errorf("sample %d auxiliary entry size %d is inconsistent", i+1, size)
		}
		infos[i].Size = size
		pos += int64(size)
	}
	return infos, nil
}

func buildIntervals(file *File, sample *Sample) error {
	var cursor uint64
	appendInterval := func(kind IntervalKind, length uint64) {
		if length == 0 {
			return
		}
		sample.Intervals = append(sample.Intervals, Interval{
			Kind:         kind,
			SampleOffset: int64(cursor),
			FileOffset:   sample.DataOffset + int64(cursor),
			Length:       int64(length),
		})
		cursor += length
	}
	if len(sample.Subsamples) == 0 {
		if sample.Params.IsProtected {
			appendInterval(IntervalProtected, uint64(sample.Size))
			sample.ProtectedBytes = uint64(sample.Size)
		} else {
			appendInterval(IntervalClear, uint64(sample.Size))
			sample.ClearBytes = uint64(sample.Size)
		}
		return nil
	}
	for _, subsample := range sample.Subsamples {
		if cursor+uint64(subsample.ClearBytes)+uint64(subsample.ProtectedBytes) > uint64(sample.Size) {
			return fmt.Errorf("subsample map exceeds sample size %d", sample.Size)
		}
		if sample.Params.IsProtected {
			appendInterval(IntervalClear, uint64(subsample.ClearBytes))
			appendInterval(IntervalProtected, uint64(subsample.ProtectedBytes))
			sample.ClearBytes += uint64(subsample.ClearBytes)
			sample.ProtectedBytes += uint64(subsample.ProtectedBytes)
		} else {
			total := uint64(subsample.ClearBytes) + uint64(subsample.ProtectedBytes)
			appendInterval(IntervalClear, total)
			sample.ClearBytes += total
		}
	}
	if cursor < uint64(sample.Size) {
		tail := uint64(sample.Size) - cursor
		sample.TrailingClear = tail
		appendInterval(IntervalClear, tail)
		sample.ClearBytes += tail
		file.Warnings = append(file.Warnings,
			fmt.Sprintf("track %d sample %d has %d trailing clear bytes outside its subsample map", sample.TrackID, sample.Number, tail))
	}
	return nil
}
