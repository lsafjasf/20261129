package bdav

import (
	"bytes"
	"encoding/binary"
	"testing"
)

type bitWriter struct {
	buf  []byte
	bits int
}

func (w *bitWriter) write(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.bits%8 == 0 {
			w.buf = append(w.buf, 0)
		}
		if v&(1<<i) != 0 {
			w.buf[len(w.buf)-1] |= 1 << (7 - w.bits%8)
		}
		w.bits++
	}
}

type epFixtureEntry struct {
	pts MediaTime
	spn uint32
}

func putBE32(dst []byte, off int, v uint32) {
	binary.BigEndian.PutUint32(dst[off:off+4], v)
}

func putBE16(dst []byte, off int, v uint16) {
	binary.BigEndian.PutUint16(dst[off:off+2], v)
}

func makeEPBody(pid uint16, entries []epFixtureEntry) []byte {
	body := make([]byte, 4)
	body[1] = 1
	body[3] = 1
	bw := &bitWriter{buf: body, bits: len(body) * 8}
	epStart := 14
	bw.write(uint64(pid), 16)
	bw.write(0, 10)
	bw.write(1, 4)
	bw.write(1, 16)
	bw.write(uint64(len(entries)), 18)
	bw.write(uint64(epStart), 32)
	for len(bw.buf) < 2+epStart {
		bw.write(0, 8)
	}

	fineStart := uint32(4 + 8)
	ep := make([]byte, 0, 12+len(entries)*4)
	tmp := make([]byte, 12)
	putBE32(tmp, 0, fineStart)
	bw2 := &bitWriter{buf: tmp[4:], bits: 0}
	pts := uint32(entries[0].pts)
	coarsePTS := (pts >> 18) &^ 1
	coarseSPN := entries[0].spn &^ 0x1ffff
	bw2.write(0, 18)
	bw2.write(uint64(coarsePTS), 14)
	bw2.write(uint64(coarseSPN), 32)
	ep = append(ep, tmp[:12]...)
	for _, e := range entries {
		fw := &bitWriter{}
		fw.write(0, 1)
		fw.write(0, 3)
		fw.write(uint64(uint32(e.pts)>>8)&0x7ff, 11)
		fw.write(uint64(e.spn&0x1ffff), 17)
		ep = append(ep, fw.buf...)
	}
	return append(bw.buf, ep...)
}

func makeCLPI(t *testing.T, pid uint16, entries []epFixtureEntry, packets uint32, includeEP bool) []byte {
	t.Helper()
	clipBody := make([]byte, 20)
	clipBody[2] = 1
	clipBody[3] = 1
	putBE32(clipBody, 8, 48000000)
	putBE32(clipBody, 12, packets)
	clipSection := make([]byte, 4+len(clipBody))
	putBE32(clipSection, 0, uint32(len(clipBody)))
	copy(clipSection[4:], clipBody)

	var cpiSection []byte
	if includeEP {
		body := makeEPBody(pid, entries)
		cpiSection = make([]byte, 4+len(body))
		putBE32(cpiSection, 0, uint32(len(body)))
		copy(cpiSection[4:], body)
	}
	total := 64 + len(cpiSection)
	out := make([]byte, total)
	copy(out[:4], "CLPI")
	copy(out[4:8], "0200")
	if includeEP {
		putBE32(out, 16, 64)
	}
	copy(out[40:], clipSection)
	copy(out[64:], cpiSection)
	return out
}

type playlistFixture struct {
	clipID string
	in     MediaTime
	out    MediaTime
	marks  []ClipMark
}

func makeMPLS(pl playlistFixture) []byte {
	listBody := make([]byte, 6)
	putBE16(listBody, 2, 1)
	pi := make([]byte, 22)
	putBE16(pi, 0, 20)
	copy(pi[2:7], pl.clipID)
	copy(pi[7:11], "M2TS")
	pi[13] = 0
	putBE32(pi, 14, uint32(pl.in))
	putBE32(pi, 18, uint32(pl.out))
	listBody = append(listBody, pi...)
	listSection := make([]byte, 4+len(listBody))
	putBE32(listSection, 0, uint32(len(listBody)))
	copy(listSection[4:], listBody)

	markBody := make([]byte, 2+14*len(pl.marks))
	putBE16(markBody, 0, uint16(len(pl.marks)))
	for i, m := range pl.marks {
		off := 2 + i*14
		markBody[off+1] = m.Type
		putBE16(markBody, off+2, m.PlayItemRef)
		putBE32(markBody, off+4, uint32(m.Time))
		putBE16(markBody, off+8, m.EntryESPID)
		putBE32(markBody, off+10, uint32(m.Duration))
	}
	markSection := make([]byte, 4+len(markBody))
	putBE32(markSection, 0, uint32(len(markBody)))
	copy(markSection[4:], markBody)

	markAddr := 40 + len(listSection)
	out := make([]byte, markAddr+len(markSection))
	copy(out[:4], "MPLS")
	copy(out[4:8], "0200")
	putBE32(out, 8, 40)
	putBE32(out, 12, uint32(markAddr))
	copy(out[40:], listSection)
	copy(out[markAddr:], markSection)
	return out
}

func encodePESTime(prefix byte, pts int64) []byte {
	out := make([]byte, 5)
	out[0] = prefix<<4 | byte((pts>>29)&0x0e) | 1
	out[1] = byte(pts >> 22)
	out[2] = byte(pts>>14) | 1
	out[3] = byte(pts >> 7)
	out[4] = byte(pts<<1) | 1
	return out
}

func makePES(pts PTS90) []byte {
	pes := []byte{0, 0, 1, 0xe0, 0, 0, 0x80, 0x80, 5}
	return append(pes, encodePESTime(2, int64(pts))...)
}

func makeM2TS(packetCount int, pid uint16, aus map[uint32]PTS90) []byte {
	out := bytes.Repeat([]byte{0xff}, packetCount*SourcePacketSize)
	for i := 0; i < packetCount; i++ {
		off := i * SourcePacketSize
		copy(out[off:off+4], []byte{0, 0, 0, 0})
		ts := out[off+4 : off+SourcePacketSize]
		ts[0] = 0x47
		ts[1] = byte(pid >> 8)
		ts[2] = byte(pid)
		ts[3] = 0x10
	}
	for spn, pts := range aus {
		off := int(spn) * SourcePacketSize
		ts := out[off+4 : off+SourcePacketSize]
		ts[1] |= 0x40
		copy(ts[4:], makePES(pts))
	}
	return out
}

func fixtureEntries() []epFixtureEntry {
	return []epFixtureEntry{
		{pts: 46080, spn: 10},
		{pts: 92160, spn: 20},
	}
}
