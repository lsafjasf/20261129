package rtptime

import (
	"errors"
	"testing"
)

func TestForwardDistanceAcrossWrap(t *testing.T) {
	tests := []struct {
		name string
		prev uint32
		curr uint32
		want uint32
	}{
		{name: "normal", prev: 100, curr: 160, want: 60},
		{name: "small wrap", prev: 0xfffffff0, curr: 0x00000010, want: 32},
		{name: "larger wrap", prev: 0xffffff00, curr: 0x00000100, want: 512},
		{name: "equal", prev: 42, curr: 42, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ForwardDistance(tt.prev, tt.curr); got != tt.want {
				t.Fatalf(
					"ForwardDistance(%#x, %#x) = %d, want %d",
					tt.prev,
					tt.curr,
					got,
					tt.want,
				)
			}
		})
	}
}

func TestCompareAcrossWrap(t *testing.T) {
	order, err := Compare(0x00000010, 0xfffffff0)
	if err != nil {
		t.Fatalf("Compare returned error: %v", err)
	}
	if order != 1 {
		t.Fatalf("post-wrap timestamp should be newer, got %d", order)
	}

	order, err = Compare(0xfffffff0, 0x00000010)
	if err != nil {
		t.Fatalf("Compare returned error: %v", err)
	}
	if order != -1 {
		t.Fatalf("pre-wrap timestamp should be older, got %d", order)
	}

	if !IsNewer(0x00000010, 0xfffffff0) {
		t.Fatal("IsNewer did not cross the 32-bit wrap")
	}
	if IsNewer(0xfffffff0, 0x00000010) {
		t.Fatal("pre-wrap timestamp reported as newer")
	}
}

func TestCompareRejectsHalfRangeAmbiguity(t *testing.T) {
	if _, err := Compare(0x80000000, 0); !errors.Is(err, ErrAmbiguousDistance) {
		t.Fatalf("Compare error = %v, want ErrAmbiguousDistance", err)
	}
	if _, err := Compare(0, 0x80000000); !errors.Is(err, ErrAmbiguousDistance) {
		t.Fatalf("Compare error = %v, want ErrAmbiguousDistance", err)
	}
	if IsNewer(0x80000000, 0) {
		t.Fatal("ambiguous timestamps must not be reported as ordered")
	}
}

func TestCheckForwardInterval(t *testing.T) {
	tests := []struct {
		name    string
		prev    uint32
		curr    uint32
		max     uint32
		want    uint32
		wantErr error
	}{
		{
			name: "wrap accepted",
			prev: 0xfffffff0,
			curr: 0x00000010,
			max:  32,
			want: 32,
		},
		{
			name: "maximum accepted",
			prev: 100,
			curr: 200,
			max:  100,
			want: 100,
		},
		{
			name:    "backward rejected",
			prev:    200,
			curr:    100,
			max:     100,
			wantErr: ErrOutOfOrder,
		},
		{
			name:    "half range ambiguous",
			prev:    100,
			curr:    100 + HalfModulus,
			max:     MaxComparableDistance,
			wantErr: ErrAmbiguousDistance,
		},
		{
			name:    "forward gap rejected",
			prev:    100,
			curr:    201,
			max:     100,
			wantErr: ErrForwardGapTooLarge,
		},
		{
			name:    "invalid maximum",
			prev:    100,
			curr:    101,
			max:     HalfModulus,
			wantErr: ErrInvalidMaxInterval,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CheckForwardInterval(tt.prev, tt.curr, tt.max)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if got != 0 {
					t.Fatalf("distance on error = %d, want 0", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("distance = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestValidateMaxInterval(t *testing.T) {
	if err := ValidateMaxInterval(MaxComparableDistance); err != nil {
		t.Fatalf("maximum comparable interval rejected: %v", err)
	}
	if err := ValidateMaxInterval(HalfModulus); !errors.Is(err, ErrInvalidMaxInterval) {
		t.Fatalf("error = %v, want ErrInvalidMaxInterval", err)
	}
}
