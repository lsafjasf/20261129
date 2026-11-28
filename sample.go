package cenc

import "fmt"

func makeSample(file *File, trackID uint32, number int, offset int64, size uint32, params EncryptionParams, info encodedSampleInfo) (*Sample, error) {
	sample := &Sample{
		TrackID:    trackID,
		Number:     number,
		DataOffset: offset,
		Size:       size,
		Params:     params,
		IV:         info.IV,
		Subsamples: info.Subsamples,
	}
	if sample.Params.Scheme == "" {
		sample.Params.Scheme = schemeCENC
	}
	if sample.Params.IsProtected {
		sample.KeyIndex = keyIndexFor(file, sample.Params.KID)
		if len(sample.IV) == 0 {
			sample.IV = append([]byte(nil), sample.Params.ConstantIV...)
		}
		if len(sample.IV) == 0 {
			return nil, fmt.Errorf("sample %d has no IV", number)
		}
	}
	if err := buildIntervals(file, sample); err != nil {
		return nil, fmt.Errorf("sample %d: %w", number, err)
	}
	return sample, nil
}

func appendTrackSamples(file *File, track *Track, offsets []int64, sizes []uint32, infos []encodedSampleInfo) error {
	if len(offsets) != len(sizes) || len(sizes) != len(infos) {
		return fmt.Errorf("sample location and encryption metadata counts differ")
	}
	for i := range sizes {
		params := track.DefaultEncryption
		if params.Scheme == "" {
			params.Scheme = track.Scheme
		}
		if group := track.SampleGroups["seig"]; group != nil {
			entry, err := groupEntryForSample(group, i)
			if err != nil {
				return fmt.Errorf("sample %d: %w", i+1, err)
			}
			if entry != nil {
				params = *entry
			}
		}
		sample, err := makeSample(file, track.ID, i+1, offsets[i], sizes[i], params, infos[i])
		if err != nil {
			return err
		}
		file.Samples = append(file.Samples, sample)
	}
	return nil
}
