package byterange

import (
	"errors"
	"math"
	"testing"
)

func TestParseByteRangeMixedBases(t *testing.T) {
	tests := []struct {
		input string
		want  ByteRange
	}{
		{"16@0", ByteRange{Offset: 0, Length: 16}},
		{"0x10@0x20", ByteRange{Offset: 32, Length: 16}},
		{"0XfF@10", ByteRange{Offset: 10, Length: 255}},
		{"bytes=0-15", ByteRange{Offset: 0, Length: 16}},
		{"bytes=0x10-0x1f", ByteRange{Offset: 16, Length: 16}},
		{"Range: bytes=32-47", ByteRange{Offset: 32, Length: 16}},
		{`BYTERANGE="32@64"`, ByteRange{Offset: 64, Length: 32}},
		{"255", ByteRange{Offset: 0, Length: 255}},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseByteRange(tt.input)
			if err != nil {
				t.Fatalf("ParseByteRange(%q): %v", tt.input, err)
			}
			if got != tt.want {
				t.Fatalf("ParseByteRange(%q) = %+v, want %+v", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseByteRangeRejectsInvalidAndOverflow(t *testing.T) {
	for _, input := range []string{
		"", "0", "-1", "1@2@3", "10-5", "bytes=10-5", "0x", "1.5@0",
		"18446744073709551615@1",
	} {
		t.Run(input, func(t *testing.T) {
			if _, err := ParseByteRange(input); err == nil {
				t.Fatalf("ParseByteRange(%q) succeeded, want error", input)
			}
		})
	}
	if _, err := (ByteRange{Offset: 1, Length: math.MaxUint64}).End(); !errors.Is(err, ErrRangeOverflow) {
		t.Fatalf("End() error = %v, want ErrRangeOverflow", err)
	}
}

func TestCheckRangesFindsOverlapGapAndBounds(t *testing.T) {
	ranges := []ByteRange{
		{Offset: 0, Length: 20},
		{Offset: 10, Length: 20},
		{Offset: 40, Length: 20},
		{Offset: 90, Length: 20},
	}
	issues := CheckRanges(100, ranges)
	counts := make(map[IssueKind]int)
	for _, issue := range issues {
		counts[issue.Kind]++
	}
	if counts[IssueOverlap] != 1 || counts[IssueGap] != 2 || counts[IssueOutOfBounds] != 1 {
		t.Fatalf("issue counts = %#v, issues = %#v", counts, issues)
	}
	for _, issue := range issues {
		if issue.Kind == IssueOverlap && (issue.Start != 10 || issue.End != 20) {
			t.Fatalf("overlap = [%d,%d), want [10,20)", issue.Start, issue.End)
		}
		if issue.Kind == IssueOutOfBounds && issue.Range != 3 {
			t.Fatalf("out-of-bounds range = %d, want 3", issue.Range)
		}
	}
}

func TestCheckRangesOverflowIsOutOfBounds(t *testing.T) {
	issues := CheckRanges(math.MaxUint64, []ByteRange{{Offset: 1, Length: math.MaxUint64}})
	if len(issues) != 1 || issues[0].Kind != IssueOutOfBounds {
		t.Fatalf("issues = %#v, want one out-of-bounds issue", issues)
	}
}
