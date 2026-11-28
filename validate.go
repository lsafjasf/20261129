package fmp4

import (
	"bytes"
	"math"
)

// TrackInfo describes one track fragment used by Inspect.
type TrackInfo struct {
	TrackID        uint32
	BaseDecodeTime uint64
	SampleCount    uint64
	SampleBytes    uint64
	Duration       uint64
}

// FragmentInfo describes a fully validated moof/mdat fragment.
type FragmentInfo struct {
	Start          int
	End            int
	SequenceNumber uint32
	SampleCount    uint64
	SampleBytes    uint64
	Tracks         []TrackInfo
}

// Result contains the longest trusted prefix and the first validation failure.
// Prefix is a slice of the input, not a copy.
type Result struct {
	Prefix             []byte
	ValidEnd           int
	Fragments          []FragmentInfo
	LastSequenceNumber uint32
	Issue              *ValidationError
}

type decodeClock struct {
	next uint64
}

// Inspect validates an appended fragmented-MP4 byte stream. Validation stops at
// the first bad fragment; it never searches past that point for a new moof.
func Inspect(data []byte) Result {
	result := Result{Prefix: data[:0]}
	tracks := make(map[uint32]decodeClock)
	lastGood := 0
	offset := 0
	sawFragment := false
	fragmentNumber := 0
	var previousSequence uint32
	haveSequence := false

	fail := func(err *ValidationError) Result {
		result.Prefix = data[:lastGood]
		result.ValidEnd = lastGood
		result.Issue = err.withFragment(fragmentNumber)
		return result
	}

	for offset < len(data) {
		b, err := readBox(data, offset)
		if err != nil {
			return fail(err)
		}
		if b.typ != "moof" {
			if b.typ == "mdat" {
				return fail(newError(ErrMalformedBox, b.start,
					"mdat at offset %d is not attached to a preceding moof", b.start))
			}
			offset = b.end
			if !sawFragment {
				lastGood = offset
			}
			continue
		}
		fragmentNumber++
		sawFragment = true

		info, mdat, end, err := inspectFragment(data, b)
		if err != nil {
			return fail(err)
		}
		if haveSequence {
			expected := previousSequence + 1
			if info.sequence != expected {
				return fail(newError(ErrSequenceNumber, info.seqOffset,
					"moof sequence %d follows %d; expected %d",
					info.sequence, previousSequence, expected))
			}
		}
		if err := checkDecodeTimes(info, tracks); err != nil {
			return fail(err)
		}
		if info.totalBytes != mdat.totalPayload {
			return fail(newError(ErrSampleSize, mdat.firstStart,
				"trun sample sizes total %d bytes, but mdat payload contains %d bytes",
				info.totalBytes, mdat.totalPayload))
		}
		if err := checkEmbeddedMoof(data, mdat, b.start); err != nil {
			return fail(err)
		}
		if err := advanceDecodeTimes(info, tracks); err != nil {
			return fail(err)
		}

		previousSequence = info.sequence
		haveSequence = true
		result.LastSequenceNumber = info.sequence
		result.Fragments = append(result.Fragments, fragmentInfo(info, b.start, end))
		lastGood = end
		offset = end
	}

	result.Prefix = data
	result.ValidEnd = len(data)
	return result
}

// Validate returns the whole input when it is valid. When validation fails, it
// returns the longest complete prefix and a non-nil error. It deliberately does
// not resynchronize at a later moof: bytes after the first bad fragment are
// never treated as the beginning of a new segment.
func Validate(data []byte) ([]byte, error) {
	result := Inspect(data)
	if result.Issue != nil {
		return result.Prefix, result.Issue
	}
	return data, nil
}

type mdatSpan struct {
	start        int
	payloadStart int
	end          int
}

type mdatSet struct {
	spans        []mdatSpan
	totalPayload uint64
	firstStart   int
}

func inspectFragment(data []byte, moofBox box) (*moofInfo, mdatSet, int, *ValidationError) {
	info, err := parseMoof(data, moofBox)
	if err != nil {
		return nil, mdatSet{}, 0, err
	}

	mdat := mdatSet{firstStart: moofBox.end}
	off := moofBox.end
	for {
		if off >= len(data) {
			if len(mdat.spans) > 0 {
				return info, mdat, off, nil
			}
			return nil, mdat, off, newError(ErrMissingMDAT, moofBox.start,
				"moof at offset %d has no mdat", moofBox.start)
		}
		b, boxErr := readBox(data, off)
		if boxErr != nil {
			if len(mdat.spans) > 0 {
				return info, mdat, off, nil
			}
			return nil, mdat, off, boxErr
		}
		if b.typ == "mdat" {
			if len(mdat.spans) == 0 {
				mdat.firstStart = b.start
			}
			mdat.spans = append(mdat.spans, mdatSpan{
				start:        b.start,
				payloadStart: b.payloadOff,
				end:          b.end,
			})
			mdat.totalPayload += b.payloadSize
			off = b.end
			continue
		}
		if len(mdat.spans) == 0 && isInterstitialBox(b.typ) {
			off = b.end
			continue
		}
		if len(mdat.spans) == 0 {
			return nil, mdat, off, newError(ErrMissingMDAT, moofBox.start,
				"moof at offset %d is followed by %q, not mdat", moofBox.start, b.typ)
		}
		return info, mdat, off, nil
	}
}

func isInterstitialBox(typ string) bool {
	return typ == "free" || typ == "skip" || typ == "emsg" || typ == "prft"
}

func checkDecodeTimes(info *moofInfo, clocks map[uint32]decodeClock) *ValidationError {
	for _, track := range info.tracks {
		if track.sampleCount == 0 || !track.hasTFDT {
			continue
		}
		clock, seen := clocks[track.trackID]
		if seen && track.baseDecodeTime < clock.next {
			return newError(ErrBaseDecodeTime, track.tfdtOffset,
				"track %d base decode time %d overlaps previous end %d",
				track.trackID, track.baseDecodeTime, clock.next).withTrack(track.trackID)
		}
	}
	return nil
}

func advanceDecodeTimes(info *moofInfo, clocks map[uint32]decodeClock) *ValidationError {
	for _, track := range info.tracks {
		if track.sampleCount == 0 || !track.hasTFDT {
			continue
		}
		if track.baseDecodeTime > math.MaxUint64-track.duration {
			return newError(ErrBaseDecodeTime, track.tfhdOffset,
				"track %d base decode time overflows uint64", track.trackID).withTrack(track.trackID)
		}
		clocks[track.trackID] = decodeClock{next: track.baseDecodeTime + track.duration}
	}
	return nil
}

func fragmentInfo(info *moofInfo, start, end int) FragmentInfo {
	out := FragmentInfo{
		Start:          start,
		End:            end,
		SequenceNumber: info.sequence,
		SampleBytes:    info.totalBytes,
	}
	for _, track := range info.tracks {
		out.SampleCount += track.sampleCount
		out.Tracks = append(out.Tracks, TrackInfo{
			TrackID:        track.trackID,
			BaseDecodeTime: track.baseDecodeTime,
			SampleCount:    track.sampleCount,
			SampleBytes:    track.sampleBytes,
			Duration:       track.duration,
		})
	}
	return out
}

func checkEmbeddedMoof(data []byte, mdat mdatSet, moofOffset int) *ValidationError {
	for _, span := range mdat.spans {
		for candidate := span.payloadStart; candidate+boxHeaderSize <= span.end; candidate++ {
			if !bytes.Equal(data[candidate+4:candidate+8], []byte("moof")) {
				continue
			}
			b, err := readBox(data, candidate)
			if err != nil || b.end > span.end {
				continue
			}
			if _, err := parseMoof(data, b); err != nil {
				continue
			}
			return newError(ErrEmbeddedFragment, candidate,
				"mdat for moof at offset %d contains another moof; refusing to splice residual data",
				moofOffset)
		}
	}
	return nil
}
