package dash

// Rat is an exact signed rational number. A zero-value Rat (Den == 0) is
// treated as exactly zero so "duration unset" stays safe to manipulate.
// Otherwise Den is positive and holds the tick rate (timescale). No floating
// point is used on any decision path so every client derives identical
// boundaries from the same manifest.
type Rat struct {
	Num int64
	Den int64 // 0 for the zero value, otherwise > 0
}

// NewRat builds a rational and normalizes a negative denominator away.
func NewRat(num, den int64) Rat {
	if den == 0 {
		if num != 0 {
			panic("dash: zero denominator with non-zero numerator")
		}
		return Rat{}
	}
	if den < 0 {
		num, den = -num, -den
	}
	return Rat{Num: num, Den: den}
}

// Seconds renders the value as a float; use only for diagnostics, never for
// comparisons that drive switching.
func (r Rat) Seconds() float64 {
	if r.Den == 0 {
		return 0
	}
	return float64(r.Num) / float64(r.Den)
}

// IsZero reports whether the value is exactly zero, including the unset
// zero-value form.
func (r Rat) IsZero() bool { return r.Den == 0 || r.Num == 0 }

// Reduce returns r in lowest terms. Keeping products reduced stops long
// timelines (e.g. 90000*48000 tick products) from overflowing int64.
func (r Rat) Reduce() Rat {
	if r.IsZero() {
		return Rat{}
	}
	g := gcd(r.Num, r.Den)
	return Rat{Num: r.Num / g, Den: r.Den / g}
}

// Add returns r+s in lowest terms.
func (r Rat) Add(s Rat) Rat {
	if r.IsZero() {
		return s
	}
	if s.IsZero() {
		return r
	}
	return NewRat(r.Num*s.Den+s.Num*r.Den, r.Den*s.Den).Reduce()
}

// Sub returns r-s.
func (r Rat) Sub(s Rat) Rat {
	if s.IsZero() {
		return r
	}
	s.Num = -s.Num
	return r.Add(s)
}

// Cmp is -1, 0 or 1 like bytes.Compare.
func (r Rat) Cmp(s Rat) int {
	if r.IsZero() {
		r = Rat{Num: 0, Den: 1}
	}
	if s.IsZero() {
		s = Rat{Num: 0, Den: 1}
	}
	left := r.Num * s.Den
	right := s.Num * r.Den
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

// Convert re-expresses r on timescale den, truncating toward negative
// infinity. Negative presentationTimeOffset therefore rounds consistently
// instead of toward zero.
func (r Rat) Convert(den int64) int64 {
	if den <= 0 {
		panic("dash: non-positive target timescale")
	}
	if r.IsZero() {
		return 0
	}
	num := r.Num * den
	q := num / r.Den
	if rem := num % r.Den; rem != 0 && num < 0 {
		q--
	}
	return q
}

// AsRat converts r onto timescale den as an exact Rat.
func (r Rat) AsRat(den int64) Rat {
	if r.IsZero() {
		return Rat{Num: 0, Den: den}
	}
	return NewRat(r.Convert(den), den)
}

// Floor returns the greatest whole number less than or equal to r.
func (r Rat) Floor() int64 {
	if r.IsZero() {
		return 0
	}
	q := r.Num / r.Den
	if rem := r.Num % r.Den; rem != 0 && r.Num < 0 {
		q--
	}
	return q
}

func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 0 {
		return -a
	}
	return a
}
