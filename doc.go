// Package emsg parses ISO/IEC 23009-1 event message boxes and schedules their
// transitions on a media presentation clock.
//
// Parse extracts scheme_id_uri, value, timescale, presentation time, duration,
// ID, and payload from version 0 and version 1 emsg boxes. Scheduler deduplicates
// logical events across repeated segments and emits start/end signals when the
// caller advances a media clock; wall-clock arrival time is never consulted.
package emsg
