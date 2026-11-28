// Package av1prefix builds byte-level OBU, frame, and tile dependency tables
// for sliced AV1 streams. It can identify the first boundary that leaves a
// frame incomplete and can copy a playable OBU prefix without decoding pixels.
package av1prefix
