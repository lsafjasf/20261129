// Package teletext recovers EBU Teletext subtitle pages from MPEG-2
// transport streams.
//
// The decoder reassembles PES packets without losing Teletext data unit
// boundaries, rebuilds Teletext rows, and keeps page state per magazine,
// page number, and subcode. Malformed input is reported with the ordinal
// and transport offset of the first bad PES packet.
package teletext

//go:generate go run ./cmd/mkfixtures
