package bd

import "encoding/binary"

type piSpec struct {
	clip  string
	stc   uint8
	in    uint32
	out   uint32
	conn  uint8
	video int
	audio int
}

type markSpec struct {
	typ      uint8
	ref      uint16
	time     uint32
	pid      uint16
	duration uint32
}

func buildMPLS(items []piSpec, marks []markSpec) []byte {
	list := make([]byte, 6)
	for _, item := range items {
		body := makePlayItemBody(item)
		list = append(list, byte(len(body)>>8), byte(len(body)))
		list = append(list, body...)
	}
	binary.BigEndian.PutUint16(list[2:4], uint16(len(items)))

	markBody := make([]byte, 2+len(marks)*14)
	binary.BigEndian.PutUint16(markBody[:2], uint16(len(marks)))
	for i, mark := range marks {
		entry := markBody[2+i*14 : 2+(i+1)*14]
		entry[1] = mark.typ
		binary.BigEndian.PutUint16(entry[2:4], mark.ref)
		binary.BigEndian.PutUint32(entry[4:8], mark.time)
		binary.BigEndian.PutUint16(entry[8:10], mark.pid)
		binary.BigEndian.PutUint32(entry[10:14], mark.duration)
	}

	appInfo := []byte{0, 0, 0, 2, 0, 1}
	listStart := 40 + len(appInfo)
	markStart := listStart + 4 + len(list)
	out := make([]byte, 40)
	copy(out[:4], "MPLS")
	copy(out[4:8], "0200")
	binary.BigEndian.PutUint32(out[8:12], uint32(listStart))
	binary.BigEndian.PutUint32(out[12:16], uint32(markStart))
	out = append(out, appInfo...)
	out = appendU32(out, uint32(len(list)))
	out = append(out, list...)
	out = appendU32(out, uint32(len(markBody)))
	out = append(out, markBody...)
	return out
}

func makePlayItemBody(item piSpec) []byte {
	body := make([]byte, 32)
	copy(body[:5], item.clip)
	copy(body[5:9], "M2TS")
	body[10] = item.conn & 0x0f
	body[11] = item.stc
	binary.BigEndian.PutUint32(body[12:16], item.in)
	binary.BigEndian.PutUint32(body[16:20], item.out)

	streams := make([]byte, 0)
	for i := 0; i < item.video; i++ {
		streams = append(streams, 0x03, 0x01, 0x10, byte(0x11+i), 0x02, 0x24, 0x61)
	}
	for i := 0; i < item.audio; i++ {
		pid := byte(0x20 + i)
		streams = append(streams,
			0x03, 0x01, 0x11, pid,
			0x05, 0x83, 0x61, 'e', 'n', 'g')
	}
	stn := make([]byte, 16)
	binary.BigEndian.PutUint16(stn[:2], uint16(len(stn)+len(streams)-2))
	stn[4] = byte(item.video)
	stn[5] = byte(item.audio)
	stn = append(stn, streams...)
	return append(body, stn...)
}

func buildCLPI(segments []Segment) []byte {
	seq := []byte{0, 1}
	grouped := make(map[int][]Segment)
	order := make([]int, 0)
	for _, segment := range segments {
		if _, ok := grouped[segment.ATCIndex]; !ok {
			order = append(order, segment.ATCIndex)
		}
		grouped[segment.ATCIndex] = append(grouped[segment.ATCIndex], segment)
	}
	for _, atc := range order {
		stcs := grouped[atc]
		seq = appendU32(seq, stcs[0].SPNStart)
		seq = append(seq, byte(len(stcs)), stcs[0].STCID)
		for _, stc := range stcs {
			seq = appendU16(seq, stc.PCRPID)
			seq = appendU32(seq, stc.SPNStart)
			seq = appendU32(seq, stc.PresentationStart)
			seq = appendU32(seq, stc.PresentationEnd)
		}
	}

	header := make([]byte, 60)
	copy(header[:4], "HDMV")
	copy(header[4:8], "0200")
	binary.BigEndian.PutUint32(header[8:12], 60)
	binary.BigEndian.PutUint32(header[56:60], 1000)
	out := appendU32(header, uint32(len(seq)))
	out = append(out, seq...)
	return out
}

func appendU16(dst []byte, v uint16) []byte {
	return append(dst, byte(v>>8), byte(v))
}

func appendU32(dst []byte, v uint32) []byte {
	return append(dst, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}
