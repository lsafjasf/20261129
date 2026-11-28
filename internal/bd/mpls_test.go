package bd

import "testing"

func TestParseMPLSPlayItemsMarksAndAudio(t *testing.T) {
	data := buildMPLS(
		[]piSpec{{clip: "00001", stc: 3, in: 45000, out: 4_500_000, conn: 1, video: 1, audio: 2}},
		[]markSpec{
			{typ: 1, ref: 0, time: 45000, duration: 90000},
			{typ: 2, ref: 0, time: 90000, pid: 0x1100},
		},
	)
	pl, err := ParseMPLS(data)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Version != "0200" || pl.PlaybackType == nil || *pl.PlaybackType != 1 {
		t.Fatalf("unexpected header: %+v", pl)
	}
	if len(pl.PlayItems) != 1 {
		t.Fatalf("play items = %d", len(pl.PlayItems))
	}
	pi := pl.PlayItems[0]
	if pi.ClipID != "00001" || pi.STCID != 3 || pi.InTime != 45000 || pi.OutTime != 4_500_000 {
		t.Fatalf("unexpected play item: %+v", pi)
	}
	if pi.Counts.Video != 1 || pi.Counts.Audio != 2 || len(pi.Streams) != 3 {
		t.Fatalf("unexpected streams: %+v", pi)
	}
	if pi.Streams[1].Category != "audio" || pi.Streams[1].Language != "eng" {
		t.Fatalf("unexpected audio stream: %+v", pi.Streams[1])
	}
	if len(pl.Marks) != 2 || !pl.Marks[0].IsChapter() || pl.Marks[1].IsChapter() {
		t.Fatalf("unexpected marks: %+v", pl.Marks)
	}
	if pl.Marks[0].Time != 45000 || pl.Marks[0].Duration != 90000 {
		t.Fatalf("unexpected chapter mark: %+v", pl.Marks[0])
	}
}

func TestParseMPLSRejectsTruncatedItem(t *testing.T) {
	data := buildMPLS(
		[]piSpec{{clip: "00001", stc: 0, in: 0, out: 45000, video: 1, audio: 1}},
		nil,
	)
	if _, err := ParseMPLS(data[:len(data)-1]); err == nil {
		t.Fatal("expected truncation error")
	}
}
