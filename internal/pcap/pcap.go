// Package pcap implements a minimal reader and writer for the classic
// (libpcap) capture file format, little-endian, microsecond resolution.
package pcap

import (
	"encoding/binary"
	"io"
)

const (
	magicMicro   = 0xA1B2C3D4
	linkEthernet = 1
)

type globalHeader struct {
	Magic        uint32
	VersionMajor uint16
	VersionMinor uint16
	Thiszone     int32
	Sigfigs      uint32
	Snaplen      uint32
	Network      uint32
}

type recordHeader struct {
	TSec    uint32
	TUSec   uint32
	CapLen  uint32
	OrigLen uint32
}

// Frame is one captured link-layer frame with its receiver timestamp.
type Frame struct {
	TSUsec int64
	Data   []byte
}

// Writer emits classic pcap files containing Ethernet frames.
type Writer struct {
	w io.Writer
}

func NewWriter(w io.Writer) (*Writer, error) {
	hdr := globalHeader{
		Magic:        magicMicro,
		VersionMajor: 2,
		VersionMinor: 4,
		Snaplen:      65535,
		Network:      linkEthernet,
	}
	if err := binary.Write(w, binary.LittleEndian, hdr); err != nil {
		return nil, err
	}
	return &Writer{w: w}, nil
}

func (pw *Writer) WriteFrame(tsUsec int64, frame []byte) error {
	hdr := recordHeader{
		TSec:    uint32(tsUsec / 1_000_000),
		TUSec:   uint32(tsUsec % 1_000_000),
		CapLen:  uint32(len(frame)),
		OrigLen: uint32(len(frame)),
	}
	if err := binary.Write(pw.w, binary.LittleEndian, hdr); err != nil {
		return err
	}
	_, err := pw.w.Write(frame)
	return err
}

// Reader streams frames from a classic pcap file.
type Reader struct {
	r   io.Reader
	buf []byte
}

func NewReader(r io.Reader) (*Reader, error) {
	var hdr globalHeader
	if err := binary.Read(r, binary.LittleEndian, &hdr); err != nil {
		return nil, err
	}
	if hdr.Magic != magicMicro || hdr.Network != linkEthernet {
		return nil, errBadCapture
	}
	return &Reader{r: r, buf: make([]byte, hdr.Snaplen)}, nil
}

// Next returns the next frame or io.EOF when the capture is exhausted.
func (pr *Reader) Next() (*Frame, error) {
	var hdr recordHeader
	if err := binary.Read(pr.r, binary.LittleEndian, &hdr); err != nil {
		return nil, err
	}
	if int(hdr.CapLen) > len(pr.buf) {
		pr.buf = make([]byte, hdr.CapLen)
	}
	buf := pr.buf[:hdr.CapLen]
	if _, err := io.ReadFull(pr.r, buf); err != nil {
		return nil, err
	}
	data := make([]byte, hdr.CapLen)
	copy(data, buf)
	return &Frame{
		TSUsec: int64(hdr.TSec)*1_000_000 + int64(hdr.TUSec),
		Data:   data,
	}, nil
}
