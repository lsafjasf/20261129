package rist

import "testing"

func TestRTPRoundTrip(t *testing.T) {
	for _, retrans := range []bool{false, true} {
		orig := RTPPacket{SSRC: 0x12345678, Sequence: 4242, Retrans: retrans, Payload: []byte("media")}
		got, err := ParseRTP(BuildRTP(orig))
		if err != nil {
			t.Fatalf("retrans=%v parse: %v", retrans, err)
		}
		if got.SSRC != orig.SSRC || got.Sequence != orig.Sequence || got.Retrans != retrans {
			t.Fatalf("retrans=%v mismatch: %+v", retrans, got)
		}
		if string(got.Payload) != "media" {
			t.Fatalf("payload = %q", got.Payload)
		}
	}
}

func TestNACKRoundTrip(t *testing.T) {
	n := NACK{SSRC: 0xAABBCCDD, PIDs: []uint16{10, 11, 12, 27}}
	got, err := ParseNACK(BuildNACK(n))
	if err != nil {
		t.Fatal(err)
	}
	if got.SSRC != n.SSRC || len(got.PIDs) != 4 {
		t.Fatalf("unexpected nack: %+v", got)
	}
	for i, pid := range n.PIDs {
		if got.PIDs[i] != pid {
			t.Fatalf("pid %d = %d want %d", i, got.PIDs[i], pid)
		}
	}
}

func TestFrameRoundTrip(t *testing.T) {
	src := [4]byte{10, 0, 0, 1}
	dst := [4]byte{10, 0, 0, 2}
	payload := BuildRTP(RTPPacket{SSRC: 1, Sequence: 7})
	frame := FrameUDP(src, dst, RTPPort, RTPPort, payload)
	dgram, err := ParseFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	if dgram.DstPort != RTPPort {
		t.Fatalf("dst port = %d", dgram.DstPort)
	}
	pkt, err := ParseRTP(dgram.Payload)
	if err != nil || pkt.Sequence != 7 {
		t.Fatalf("rtp parse: %v %+v", err, pkt)
	}
}
