package pcap

import "errors"

var (
	errBadCapture = errors.New("unsupported pcap: expected little-endian Ethernet capture")
)
