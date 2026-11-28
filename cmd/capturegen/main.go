// capturegen synthesizes a deterministic RIST-style receiver capture that
// contains original packets, duplicates, late originals, successful NACK
// retransmissions and permanently missing sequence numbers.
package main

import (
	"os"

	"ristrecovery/internal/pcap"
	"ristrecovery/internal/rist"
)

type kind int

const (
	kindRTP kind = iota
	kindDuplicate
	kindRetrans
	kindNACK
)

type event struct {
	tsUsec  int64
	session string
	ssrc    uint32
	srcIP   [4]byte
	dstIP   [4]byte
	kind    kind
	seq     uint16
}

func ip(a, b, c, d byte) [4]byte { return [4]byte{a, b, c, d} }

func rtp(ts int64, session string, ssrc uint32, src, dst [4]byte, seq uint16) event {
	return event{tsUsec: ts, session: session, ssrc: ssrc, srcIP: src, dstIP: dst, kind: kindRTP, seq: seq}
}

func dup(ts int64, session string, ssrc uint32, src, dst [4]byte, seq uint16) event {
	e := rtp(ts, session, ssrc, src, dst, seq)
	e.kind = kindDuplicate
	return e
}

func retrans(ts int64, session string, ssrc uint32, src, dst [4]byte, seq uint16) event {
	e := rtp(ts, session, ssrc, src, dst, seq)
	e.kind = kindRetrans
	return e
}

func nack(ts int64, session string, ssrc uint32, src, dst [4]byte, seq uint16) event {
	return event{tsUsec: ts, session: session, ssrc: ssrc, srcIP: src, dstIP: dst, kind: kindNACK, seq: seq}
}

// scenario returns a time-ordered, deterministic list of receiver events.
func scenario() []event {
	const (
		ssrcA = 0xA1100001
		ssrcB = 0xB2200002
	)
	srcA, dstA := ip(10, 0, 0, 1), ip(10, 0, 0, 2)
	srcB, dstB := ip(10, 1, 0, 1), ip(10, 1, 0, 2)

	var ev []event
	// Session A exercises every disposition, including a permanent loss.
	ev = append(ev,
		rtp(0, "A", ssrcA, srcA, dstA, 100),
		rtp(20000, "A", ssrcA, srcA, dstA, 101),
		dup(25000, "A", ssrcA, srcA, dstA, 101),
		// 102 missing on the media path; NACK then successful retransmit.
		nack(41000, "A", ssrcA, srcA, dstA, 102),
		retrans(70000, "A", ssrcA, srcA, dstA, 102),
		rtp(40000, "A", ssrcA, srcA, dstA, 103),
		// 104: original is delayed and arrives after retransmit.
		nack(61000, "A", ssrcA, srcA, dstA, 104),
		retrans(90000, "A", ssrcA, srcA, dstA, 104),
		rtp(150000, "A", ssrcA, srcA, dstA, 104),
		rtp(60000, "A", ssrcA, srcA, dstA, 105),
		// 106 is never recovered: playout deadline expires first.
		nack(81000, "A", ssrcA, srcA, dstA, 106),
		rtp(80000, "A", ssrcA, srcA, dstA, 107),
		rtp(100000, "A", ssrcA, srcA, dstA, 108),
		rtp(120000, "A", ssrcA, srcA, dstA, 109),
		rtp(140000, "A", ssrcA, srcA, dstA, 110),
		// 111: late original beats the retransmission (no retrans bit).
		nack(161000, "A", ssrcA, srcA, dstA, 111),
		rtp(170000, "A", ssrcA, srcA, dstA, 111),
		rtp(160000, "A", ssrcA, srcA, dstA, 112),
	)

	// Session B: one retransmit success and one duplicate only.
	ev = append(ev,
		rtp(5000, "B", ssrcB, srcB, dstB, 50000),
		rtp(25000, "B", ssrcB, srcB, dstB, 50001),
		nack(46000, "B", ssrcB, srcB, dstB, 50002),
		retrans(75000, "B", ssrcB, srcB, dstB, 50002),
		rtp(45000, "B", ssrcB, srcB, dstB, 50003),
		dup(55000, "B", ssrcB, srcB, dstB, 50003),
	)
	return ev
}

func main() {
	out := "artifacts/rist-capture.pcap"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}

	f, err := os.Create(out)
	if err != nil {
		panic(err)
	}
	defer f.Close()

	w, err := pcap.NewWriter(f)
	if err != nil {
		panic(err)
	}

	for _, e := range scenario() {
		var payload []byte
		var port uint16
		switch e.kind {
		case kindNACK:
			payload = rist.BuildNACK(rist.NACK{SSRC: e.ssrc, PIDs: []uint16{e.seq}})
			port = rist.RTCPPort
		case kindRTP, kindDuplicate:
			payload = rist.BuildRTP(rist.RTPPacket{SSRC: e.ssrc, Sequence: e.seq})
			port = rist.RTPPort
		case kindRetrans:
			payload = rist.BuildRTP(rist.RTPPacket{SSRC: e.ssrc, Sequence: e.seq, Retrans: true})
			port = rist.RTPPort
		}
		frame := rist.FrameUDP(e.srcIP, e.dstIP, port, port, payload)
		if err := w.WriteFrame(e.tsUsec, frame); err != nil {
			panic(err)
		}
	}
}
