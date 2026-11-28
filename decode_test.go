package teletext_test

import (
	"bytes"
	"os"
	"testing"

	teletext "ttxrecover"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func pageByKey(pages []teletext.Page, page int, subcode uint16) *teletext.Page {
	for i := range pages {
		if pages[i].Number == page && pages[i].Subcode == subcode {
			return &pages[i]
		}
	}
	return nil
}

func rowText(page *teletext.Page, number int) string {
	for _, row := range page.Rows {
		if row.Number == number {
			return row.Text
		}
	}
	return ""
}

func TestDecodeRollingDualAndHiddenPages(t *testing.T) {
	report, err := teletext.DecodeBytes(readFixture(t, "subtitles.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", report.Errors)
	}
	if len(report.PES) != 3 {
		t.Fatalf("got %d PES packets, want 3", len(report.PES))
	}
	if len(report.Lines) != 17 {
		t.Fatalf("got %d reconstructed lines, want 17", len(report.Lines))
	}
	foundSplitRow := false
	for _, line := range report.Lines {
		if line.PESNumber == 1 && line.Packet == 23 && line.Text == "WORLD" {
			foundSplitRow = true
		}
	}
	if !foundSplitRow {
		t.Fatal("row split across TS packets was not reconstructed")
	}

	page888 := pageByKey(report.Pages, 888, 0x001)
	if page888 == nil {
		t.Fatal("page 888/1 is missing")
	}
	if !page888.Subtitle || !page888.Update || page888.Transmissions != 3 {
		t.Fatalf("unexpected page 888 state: %+v", *page888)
	}
	for row, want := range map[int]string{22: "HELLO", 23: "AGAIN", 24: "RESET"} {
		if got := rowText(page888, row); got != want {
			t.Errorf("page 888 row %d = %q, want %q", row, got, want)
		}
	}

	page889 := pageByKey(report.Pages, 889, 0x001)
	if page889 == nil || rowText(page889, 1) != "DUAL" {
		t.Fatalf("dual page 889 state is wrong: %+v", page889)
	}

	hidden := pageByKey(report.Pages, 888, 0x002)
	if hidden == nil || !hidden.Hidden || !hidden.InhibitDisplay ||
		rowText(hidden, 2) != "SECRET" {
		t.Fatalf("hidden subpage state is wrong: %+v", hidden)
	}

	page890 := pageByKey(report.Pages, 890, 0x001)
	if page890 == nil || rowText(page890, 1) != "NEW" {
		t.Fatalf("erase-page state is wrong: %+v", page890)
	}
	for _, row := range page890.Rows {
		if row.Text == "OLD" {
			t.Fatal("page erase retained a row from the previous transmission")
		}
	}

	if report.PES[0].PTS == nil || *report.PES[0].PTS != 90000 {
		t.Fatalf("PTS was not decoded: %+v", report.PES[0])
	}
}

func TestDecodeReportsFirstBadPESAndRecovers(t *testing.T) {
	report, err := teletext.DecodeBytes(readFixture(t, "bad_pes.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if report.FirstError == nil {
		t.Fatal("expected a first PES error")
	}
	if report.FirstError.PESNumber != 3 || report.FirstError.PESIndex != 2 {
		t.Fatalf("first error points at PES %d/%d, want 3/2",
			report.FirstError.PESIndex, report.FirstError.PESNumber)
	}
	if report.FirstError.Kind != "truncated-data-unit" {
		t.Fatalf("first error kind = %q", report.FirstError.Kind)
	}
	if pes, ok := report.FirstErroneousPES(); !ok || pes.Number != 3 {
		t.Fatalf("FirstErroneousPES() = %+v, %v", pes, ok)
	}
	if len(report.PES) != 4 || report.PES[2].ErrorCount == 0 ||
		report.PES[3].ErrorCount != 0 {
		t.Fatalf("unexpected PES errors: %+v", report.PES)
	}
	page := pageByKey(report.Pages, 888, 0x001)
	if page == nil || rowText(page, 24) != "AFTER BAD" {
		t.Fatalf("decoder did not recover after bad PES: %+v", page)
	}
}

func TestDecodeSkipsLeadingGarbage(t *testing.T) {
	stream := append([]byte{0x00, 0x11, 0x22}, readFixture(t, "subtitles.ts")...)
	report, err := teletext.DecodeBytes(stream)
	if err != nil {
		t.Fatal(err)
	}
	if report.SkippedBytes != 3 {
		t.Fatalf("SkippedBytes = %d, want 3", report.SkippedBytes)
	}
	if len(report.PES) != 3 {
		t.Fatalf("got %d PES packets after resync, want 3", len(report.PES))
	}
}

func TestDecodeM2TSAndRSPacketSizes(t *testing.T) {
	base := readFixture(t, "subtitles.ts")
	for _, tc := range []struct {
		name   string
		size   int
		prefix int
		suffix int
	}{
		{name: "M2TS", size: 192, prefix: 4},
		{name: "RS", size: 204, suffix: 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stream []byte
			for offset := 0; offset < len(base); offset += 188 {
				stream = append(stream, make([]byte, tc.prefix)...)
				stream = append(stream, base[offset:offset+188]...)
				stream = append(stream, make([]byte, tc.suffix)...)
			}
			report, err := teletext.DecodeWithOptions(
				bytes.NewReader(stream), teletext.Options{PacketSize: tc.size})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.PES) != 3 || pageByKey(report.Pages, 888, 1) == nil {
				t.Fatalf("packet size %d decode failed: %+v", tc.size, report)
			}
		})
	}
}
