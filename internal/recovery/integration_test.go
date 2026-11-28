package recovery_test

import (
	"bytes"
	"testing"

	"ristrecovery/internal/pcap"
	"ristrecovery/internal/recovery"
	"ristrecovery/internal/rist"
)

// TestCapturePipeline feeds synthetic RIST frames through real pcap
// serialization and parsing, then asserts the corrected classification.
func TestCapturePipeline(t *testing.T) {
	const ssrc uint32 = 7
	var buf bytes.Buffer
	writer, err := pcap.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}

	media := func(ts int64, seq uint16, retrans bool) {
		payload := rist.BuildRTP(rist.RTPPacket{SSRC: ssrc, Sequence: seq, Retrans: retrans})
		frame := rist.FrameUDP([4]byte{1, 1, 1, 1}, [4]byte{2, 2, 2, 2},
			rist.RTPPort, rist.RTPPort, payload)
		if err := writer.WriteFrame(ts, frame); err != nil {
			t.Fatal(err)
		}
	}
	nack := func(ts int64, seq uint16) {
		payload := rist.BuildNACK(rist.NACK{SSRC: ssrc, PIDs: []uint16{seq}})
		frame := rist.FrameUDP([4]byte{1, 1, 1, 1}, [4]byte{2, 2, 2, 2},
			rist.RTCPPort, rist.RTCPPort, payload)
		if err := writer.WriteFrame(ts, frame); err != nil {
			t.Fatal(err)
		}
	}

	media(0, 1, false)
	media(5, 1, false)  // duplicate
	media(10, 3, false) // opens gap 2
	nack(12, 2)
	media(40, 2, true)  // retransmit recovery
	media(60, 2, false) // late copy after recovery -> discarded

	reader, err := pcap.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	engine := recovery.NewEngine(100)
	for {
		frame, err := reader.Next()
		if err != nil {
			break
		}
		dgram, err := rist.ParseFrame(frame.Data)
		if err != nil {
			t.Fatal(err)
		}
		switch dgram.DstPort {
		case rist.RTCPPort:
			n, err := rist.ParseNACK(dgram.Payload)
			if err != nil {
				t.Fatal(err)
			}
			engine.HandleNACK(n.SSRC, frame.TSUsec, n.PIDs)
		case rist.RTPPort:
			pkt, err := rist.ParseRTP(dgram.Payload)
			if err != nil {
				t.Fatal(err)
			}
			engine.HandleRTP(pkt.SSRC, pkt.Sequence, pkt.Retrans, frame.TSUsec)
		}
	}
	engine.Flush()

	stats := engine.Stats()
	if len(stats) != 1 {
		t.Fatalf("sessions = %d", len(stats))
	}
	s := stats[0]
	if s.OriginalInOrder != 2 || s.Duplicates != 1 || s.LateDuplicates != 1 ||
		s.RetransRecovered != 1 || s.Unavailable != 0 || s.NACKs != 1 {
		t.Fatalf("unexpected stats: %+v", s)
	}
	if s.LegacyRecovered != 2 {
		t.Fatalf("legacy = %d, want 2 (duplicate + retransmit)", s.LegacyRecovered)
	}
}
