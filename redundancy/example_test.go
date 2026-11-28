package redundancy_test

import (
	"fmt"

	"smpte2022-7/redundancy"
	"smpte2022-7/rtp"
)

func examplePacket(ssrc uint32, seq uint16, ts uint32, payload string) *rtp.Packet {
	buf := make([]byte, 12+len(payload))
	buf[0] = 0x80
	buf[1] = 96
	buf[2] = byte(seq >> 8)
	buf[3] = byte(seq)
	buf[4] = byte(ts >> 24)
	buf[5] = byte(ts >> 16)
	buf[6] = byte(ts >> 8)
	buf[7] = byte(ts)
	buf[8] = byte(ssrc >> 24)
	buf[9] = byte(ssrc >> 16)
	buf[10] = byte(ssrc >> 8)
	buf[11] = byte(ssrc)
	copy(buf[12:], payload)
	p, err := rtp.Parse(buf)
	if err != nil {
		panic(err)
	}
	return p
}

func ExampleBuffer() {
	// 32 in-flight positions per SSRC, up to 8 SSRCs, 5 ms redundancy window.
	buf, outcomes := redundancy.NewBuffer(redundancy.Config{
		PerSSRCWindow: 32,
		MaxSSRCs:      8,
	})
	defer buf.Close()

	go func() {
		const ssrc uint32 = 0x01020304
		buf.InsertPacket(redundancy.PathA, examplePacket(ssrc, 0, 1000, "hit"))
		buf.InsertPacket(redundancy.PathB, examplePacket(ssrc, 0, 1000, "hit"))

		buf.InsertPacket(redundancy.PathA, examplePacket(ssrc, 1, 1001, "only-A"))

		buf.InsertPacket(redundancy.PathA, examplePacket(ssrc, 2, 1002, "alpha"))
		buf.InsertPacket(redundancy.PathB, examplePacket(ssrc, 2, 1002, "beta"))

		buf.Flush()
	}()

	for i := 0; i < 3; i++ {
		o := <-outcomes
		switch o.Class {
		case redundancy.OutcomeHit:
			fmt.Println("hit", o.Packet.SequenceNumber)
		case redundancy.OutcomeComplement:
			fmt.Println("complement", o.Packet.SequenceNumber, o.ReceivedPath)
		case redundancy.OutcomeConflict:
			fmt.Println("conflict", o.Packet.SequenceNumber,
				string(o.Packet.Payload), string(o.Alt.Payload))
		}
	}
	// Output:
	// hit 0
	// complement 1 A
	// conflict 2 alpha beta
}
