package dash

import "testing"

func TestRatConvertFloor(t *testing.T) {
	cases := []struct {
		r    Rat
		den  int64
		want int64
	}{
		{NewRat(1, 2), 10, 5},
		{NewRat(1, 3), 10, 3},   // 3.333 -> floor
		{NewRat(-1, 3), 10, -4}, // -3.333 -> floor, not truncation
		{NewRat(-4, 2), 10, -20},
	}
	for _, c := range cases {
		if got := c.r.Convert(c.den); got != c.want {
			t.Errorf("Convert(%v,%d)=%d want %d", c.r, c.den, got, c.want)
		}
	}
}

func TestRatCmpAndArith(t *testing.T) {
	a := NewRat(1, 3)
	b := NewRat(2, 6) // same value, different timescale
	if a.Cmp(b) != 0 {
		t.Fatalf("expected equality across timescales: %v vs %v", a, b)
	}
	if a.Add(b).Cmp(NewRat(2, 3)) != 0 {
		t.Fatalf("add mismatch: %v", a.Add(b))
	}
	if b.Sub(a).Cmp(NewRat(0, 1)) != 0 {
		t.Fatalf("sub mismatch: %v", b.Sub(a))
	}
}

func TestRatMixedTimescaleExact(t *testing.T) {
	// 48kHz audio tick and 90kHz video tick must compare without float drift.
	audio := NewRat(1024, 48000)
	video := audio.AsRat(90000)
	if video.Num != 1920 {
		t.Fatalf("expected 1920 video ticks, got %d", video.Num)
	}
	if video.Cmp(audio) != 0 {
		t.Fatalf("timescale conversion changed value")
	}
}

func TestGCD(t *testing.T) {
	if got := gcd(12, 18); got != 6 {
		t.Fatalf("gcd=%d want 6", got)
	}
}
