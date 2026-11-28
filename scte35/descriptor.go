package scte35

import "fmt"

const segmentationDescriptorTag = 0x02

func parseDescriptors(data []byte) ([]Descriptor, error) {
	var descriptors []Descriptor
	for offset := 0; offset < len(data); {
		if len(data)-offset < 2 {
			return nil, fmt.Errorf("truncated splice descriptor at offset %d", offset)
		}
		tag := data[offset]
		length := int(data[offset+1])
		offset += 2
		if len(data)-offset < length {
			return nil, fmt.Errorf("truncated splice descriptor 0x%02x: have %d bytes, need %d",
				tag, len(data)-offset, length)
		}
		payload := data[offset : offset+length]
		offset += length

		descriptor := Descriptor{Tag: tag, Data: payload}
		if tag == segmentationDescriptorTag {
			if err := parseSegmentationDescriptor(&descriptor); err != nil {
				return nil, fmt.Errorf("parse segmentation descriptor: %w", err)
			}
		}
		descriptors = append(descriptors, descriptor)
	}
	return descriptors, nil
}

func parseSegmentationDescriptor(descriptor *Descriptor) error {
	br := newBitReader(descriptor.Data)
	eventID, err := br.readBits(32)
	if err != nil {
		return err
	}
	id := uint32(eventID)
	descriptor.SegmentationEventID = &id

	canceled, err := br.readBits(1)
	if err != nil {
		return err
	}
	if err := br.skip(7); err != nil {
		return err
	}
	descriptor.SegmentationCanceled = canceled == 1
	if descriptor.SegmentationCanceled {
		return nil
	}

	program, err := br.readBits(1)
	if err != nil {
		return err
	}
	durationFlag, err := br.readBits(1)
	if err != nil {
		return err
	}
	notRestricted, err := br.readBits(1)
	if err != nil {
		return err
	}
	programFlag := program == 1
	descriptor.SegmentationProgram = &programFlag
	if notRestricted == 0 {
		if err := br.skip(5); err != nil {
			return err
		}
	} else if err := br.skip(5); err != nil {
		return err
	}

	if !programFlag {
		componentCount, err := br.readBits(8)
		if err != nil {
			return err
		}
		for range int(componentCount) {
			if _, err := br.readByte(); err != nil {
				return err
			}
			if err := br.skip(7); err != nil {
				return err
			}
			if _, err := br.readBits(33); err != nil {
				return err
			}
		}
	}
	if durationFlag == 1 {
		duration, err := br.readBits(40)
		if err != nil {
			return err
		}
		descriptor.SegmentationDuration = &duration
	}

	upidType, err := br.readByte()
	if err != nil {
		return err
	}
	upidLength, err := br.readByte()
	if err != nil {
		return err
	}
	upid, err := br.readBytes(int(upidLength))
	if err != nil {
		return err
	}
	descriptor.SegmentationUPIDType = &upidType
	descriptor.SegmentationUPID = append([]byte(nil), upid...)

	segmentationType, err := br.readByte()
	if err != nil {
		return err
	}
	descriptor.SegmentationTypeID = &segmentationType
	if _, err := br.readByte(); err != nil { // segment_num
		return err
	}
	if _, err := br.readByte(); err != nil { // segments_expected
		return err
	}
	if segmentationType == 0x34 || segmentationType == 0x36 ||
		segmentationType == 0x38 || segmentationType == 0x3A {
		subNumber, err := br.readByte()
		if err != nil {
			return err
		}
		descriptor.SegmentationSubNumber = &subNumber
		if _, err := br.readByte(); err != nil { // sub_segments_expected
			return err
		}
	}
	return nil
}
