package fmp4

import "fmt"

// ErrorKind identifies why validation stopped.
type ErrorKind string

const (
	ErrTruncatedBox     ErrorKind = "truncated_box"
	ErrTruncatedMDAT    ErrorKind = "truncated_mdat"
	ErrMalformedBox     ErrorKind = "malformed_box"
	ErrMissingMFHD      ErrorKind = "missing_mfhd"
	ErrMissingTFHD      ErrorKind = "missing_tfhd"
	ErrMissingTFDT      ErrorKind = "missing_tfdt"
	ErrMissingMDAT      ErrorKind = "missing_mdat"
	ErrSequenceNumber   ErrorKind = "sequence_number"
	ErrBaseDecodeTime   ErrorKind = "base_decode_time"
	ErrSampleSize       ErrorKind = "sample_size"
	ErrEmbeddedFragment ErrorKind = "embedded_fragment"
)

// ValidationError points at the first byte range where the fragment chain
// stopped being safely appendable.
type ValidationError struct {
	Kind     ErrorKind
	Offset   int
	Fragment int
	TrackID  uint32
	Message  string
}

func (e *ValidationError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s at offset %d: %s", e.Kind, e.Offset, e.Message)
}

func (e *ValidationError) withFragment(n int) *ValidationError {
	if e != nil {
		e.Fragment = n
	}
	return e
}

func (e *ValidationError) withTrack(id uint32) *ValidationError {
	if e != nil {
		e.TrackID = id
	}
	return e
}
