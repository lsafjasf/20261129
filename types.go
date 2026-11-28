// Package keyreq decides when a video receiver should ask the sender for a
// keyframe and records the resulting recovery.
package keyreq

import "time"

// Action is the action the caller should take after observing a frame or
// advancing the retest timer.
type Action uint8

const (
	// ActionNone means that no keyframe request should be sent.
	ActionNone Action = iota
	// ActionRequest means that the first keyframe request for a damage epoch
	// is due.
	ActionRequest
	// ActionRetest means that a previous request has not recovered and another
	// keyframe request is due.
	ActionRetest
)

func (a Action) String() string {
	switch a {
	case ActionRequest:
		return "request"
	case ActionRetest:
		return "retest"
	default:
		return "none"
	}
}

// Reason explains why a decision was made.
type Reason string

const (
	// ReasonReferenceDamage means that a corrupt frame can be used as a
	// reference, so future frames are at risk.
	ReasonReferenceDamage Reason = "reference_damage"
	// ReasonPropagation means that the current frame depends on a frame that is
	// already known to be corrupt.
	ReasonPropagation Reason = "reference_propagation"
	// ReasonConsecutiveDamage means that enough consecutive frames were damaged.
	ReasonConsecutiveDamage Reason = "consecutive_damage"
	// ReasonBufferPressure means that the playback buffer has little time left
	// for a keyframe to arrive.
	ReasonBufferPressure Reason = "buffer_pressure"
	// ReasonRetestTimeout means that a previous keyframe request did not recover
	// the stream before the retest deadline.
	ReasonRetestTimeout Reason = "retest_timeout"
)

// Frame is the decoder result for one complete video frame. ID must be unique
// within a stream and At must be nondecreasing for calls to Observe.
//
// A frame can be corrupt itself, or it can be a clean decode whose output is
// still damaged because References contains a corrupt frame. In the latter
// case the controller records propagation automatically.
type Frame struct {
	// ID identifies the frame in decoder logs and reference lists.
	ID uint64
	// At is the observation time on the caller's monotonic timeline.
	At time.Duration
	// Keyframe marks an independently decodable recovery frame.
	Keyframe bool
	// Corrupt means this frame's decoded output is invalid.
	Corrupt bool
	// IsReference means future frames are allowed to reference this frame.
	IsReference bool
	// References lists frame IDs used by this frame for prediction.
	References []uint64
	// BufferMargin is the playback headroom available before an underrun.
	BufferMargin time.Duration
}

// Decision tells the caller whether to send a keyframe request now.
type Decision struct {
	Action  Action
	Reasons []Reason
	// RetryIn is the time from the observation or tick to the next scheduled
	// retest. It is zero when there is no retest scheduled.
	RetryIn time.Duration
}

// ShouldSend reports whether this decision requires a keyframe request.
func (d Decision) ShouldSend() bool {
	return d.Action != ActionNone
}

// EventKind identifies an audited state transition.
type EventKind string

const (
	// EventRequest is one PLI/keyframe request, including retests. Attempt is
	// one for the first request in a damage epoch.
	EventRequest EventKind = "keyframe_request"
	// EventRecovery is a valid keyframe that recovered the stream.
	EventRecovery EventKind = "recovery_frame"
)

// Event is an immutable audit record. Every emitted request and every recovery
// keyframe produces one event.
type Event struct {
	Kind           EventKind
	At             time.Duration
	FrameID        uint64
	Attempt        int
	Reasons        []Reason
	BadFrames      int
	ReferenceDepth int
	BufferMargin   time.Duration
	RetestAfter    time.Duration
	Outage         time.Duration
	Requests       int
}

// Pending describes an unresolved damage epoch.
type Pending struct {
	Active       bool
	FirstAt      time.Duration
	FirstFrameID uint64
	Requests     int
	NextRetestAt time.Duration
}
