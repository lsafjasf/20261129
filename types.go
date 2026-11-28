// Package quicmedia reconstructs media objects from QUIC fragment records.
//
// A QUIC stream is an ordered byte stream, but a recorded media stream may
// carry many objects. Stream offsets are meaningful only inside the
// (StreamID, ObjectSeq) scope: an offset in one object must never be used to
// position bytes from another object. The Replayer deliberately does not
// require stream offsets to be contiguous across objects, nor does it require
// objects to finish in sequence order.
package quicmedia

import "errors"

var (
	// ErrStreamClosed means a fragment arrived after the stream's FIN.
	ErrStreamClosed = errors.New("quicmedia: fragment after stream close")
	// ErrInvalidFragment means the record has an invalid range or is empty
	// without carrying a final/stream-fin marker.
	ErrInvalidFragment = errors.New("quicmedia: invalid fragment")
	// ErrOverlapConflict means two writes cover the same object bytes with
	// different payloads while RejectConflicts is in effect.
	ErrOverlapConflict = errors.New("quicmedia: conflicting overlapping write")
	// ErrObjectComplete means a fragment targets an object that was already
	// replayed. A new object must use a new object sequence.
	ErrObjectComplete = errors.New("quicmedia: object already completed")
	// ErrFinalConflict means one object received inconsistent final offsets.
	ErrFinalConflict = errors.New("quicmedia: conflicting object final offset")
	// ErrDataAfterFinal means a fragment extends past a previously declared
	// object end.
	ErrDataAfterFinal = errors.New("quicmedia: data after object final offset")
	// ErrDataBeforeStart means a fragment starts before the declared object
	// start offset.
	ErrDataBeforeStart = errors.New("quicmedia: data before object start offset")
	// ErrStartConflict means one object received inconsistent start offsets.
	ErrStartConflict = errors.New("quicmedia: conflicting object start offset")
)

// Fragment is one recorded QUIC media fragment.
//
// StreamOffset is an absolute QUIC stream offset. Data therefore occupies the
// half-open stream range [StreamOffset, StreamOffset+len(Data)). The same
// offset may occur in different objects and in different streams; neither is
// an error.
type Fragment struct {
	StreamID     uint64
	ObjectSeq    uint64
	StreamOffset uint64
	Data         []byte

	// First marks this fragment as the beginning of the object. It establishes
	// StreamOffset as the object's start. An offset of zero is also treated as
	// a known start even when First is false.
	//
	// If neither is present, the Replayer cannot distinguish a genuinely
	// one-fragment object at a high offset from one whose prefix is still in
	// flight. Such an object is held until stream FIN/CloseStream.
	First bool
	// Final marks the last fragment of this object. The object end is
	// StreamOffset+len(Data), even when Data is empty.
	Final bool
	// StreamFin reports that this record also carried the stream FIN. Pending
	// objects on the stream are sealed by the Replayer.
	StreamFin bool
}

// Range is a half-open stream-offset range.
type Range struct {
	Start uint64
	End   uint64
}

// Object is a reconstructed media object.
//
// Data is ordered by its original stream offsets. Complete is false only when
// CloseStream/CloseAll had to seal an object with one or more gaps. In that
// case Missing describes the gaps and Data must not be decoded as one object.
type Object struct {
	StreamID  uint64
	ObjectSeq uint64
	Start     uint64
	End       uint64
	Data      []byte
	Complete  bool
	Missing   []Range
}

// OverlapPolicy controls what happens when two fragments write different
// bytes to the same (stream, object, offset).
type OverlapPolicy uint8

const (
	// RejectConflicts accepts identical overlap (useful for retransmission),
	// but returns ErrOverlapConflict if the bytes differ. This is the default.
	RejectConflicts OverlapPolicy = iota
	// NewestWins lets the fragment processed last replace the overlapping
	// bytes from earlier fragments.
	NewestWins
	// OldestWins keeps bytes from earlier fragments and drops the overlapping
	// part of the new fragment.
	OldestWins
)

// Stats contains cumulative Replayer counters. It is informational only.
type Stats struct {
	Fragments         uint64
	Bytes             uint64
	OverlapBytes      uint64
	ConflictingBytes  uint64
	CompletedObjects  uint64
	IncompleteObjects uint64
	StreamsClosed     uint64
	Rejected          uint64
}

// Option configures a Replayer.
type Option func(*Replayer)

// WithOverlapPolicy selects how conflicting overlapping writes are handled.
func WithOverlapPolicy(policy OverlapPolicy) Option {
	return func(r *Replayer) {
		if policy <= OldestWins {
			r.overlap = policy
		}
	}
}
