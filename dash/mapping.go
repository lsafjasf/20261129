package dash

import "errors"

// Mapping converts between the three clock domains a DASH player juggles:
//
//	media time t_m        sample timeline inside one AdaptationSet, origin at
//	                      the earliest sample of the representation;
//	period time t_p       zero at the period start, in timeline ticks;
//	presentation time t_T the unified MPD timeline shared by every period.
//
// The governing identity (ISO/IEC 23009-1) is
//
//	t_T = periodStart + (t_m - presentationTimeOffset)
//
// All conversions are exact rationals; the convenience integer helpers exist
// for players that work in a fixed timescale and document their rounding.
type Mapping struct {
	tl Timeline
}

// NewMapping binds a converter to a normalized timeline.
func NewMapping(tl Timeline) *Mapping { return &Mapping{tl: tl} }

var (
	errNoPeriod   = errors.New("dash: presentation time is not covered by any period")
	errNoAdaptSet = errors.New("dash: period has no matching adaptation set")
	errOutOfRange = errors.New("dash: time is outside the period interval")
)

// findPeriod locates the period owning presentation time t.
func (m *Mapping) findPeriod(t Rat) (*Period, error) {
	p := m.tl.AtTime(t)
	if p == nil {
		return nil, errNoPeriod
	}
	return p, nil
}

// findSet picks the adaptation set for a content type, role and language. The
// selection is deterministic: exact contentType/role/lang match first, then
// contentType/lang, then contentType alone; ties resolve by document order.
func (p *Period) findSet(contentType, role, lang string) (*AdaptationSet, error) {
	score := func(s *AdaptationSet) int {
		n := 0
		if s.ContentType == contentType {
			n += 4
		}
		if s.Role == role && role != "" {
			n += 2
		}
		if s.Lang == lang && lang != "" {
			n++
		}
		return n
	}
	best := -1
	bestScore := 0
	for i := range p.Sets {
		s := &p.Sets[i]
		if s.ContentType != contentType {
			continue
		}
		if n := score(s); n > bestScore {
			best, bestScore = i, n
		}
	}
	if best < 0 {
		return nil, errNoAdaptSet
	}
	return &p.Sets[best], nil
}

// PresentationToPeriod maps unified presentation time to period-relative time
// (zero at the period start, expressed in the timeline timescale).
func (m *Mapping) PresentationToPeriod(presentation Rat) (*Period, Rat, error) {
	p, err := m.findPeriod(presentation)
	if err != nil {
		return nil, Rat{}, err
	}
	return p, presentation.Sub(p.Start), nil
}

// PeriodToPresentation is the inverse of PresentationToPeriod.
func (m *Mapping) PeriodToPresentation(uid int, periodTime Rat) (Rat, error) {
	p, err := m.tl.byUID(uid)
	if err != nil {
		return Rat{}, err
	}
	if periodTime.Cmp(NewRat(0, m.tl.Timescale)) < 0 || periodTime.Cmp(p.Duration) > 0 {
		return Rat{}, errOutOfRange
	}
	return p.Start.Add(periodTime), nil
}

// PresentationToMedia maps presentation time to the media-time domain of one
// adaptation set, applying its presentationTimeOffset:
//
//	t_m = t_T - periodStart + PTO
//
// The returned Rat is expressed on the adaptation set's own timescale.
func (m *Mapping) PresentationToMedia(presentation Rat, contentType, role, lang string) (*Period, *AdaptationSet, Rat, error) {
	p, err := m.findPeriod(presentation)
	if err != nil {
		return nil, nil, Rat{}, err
	}
	set, err := p.findSet(contentType, role, lang)
	if err != nil {
		return p, nil, Rat{}, err
	}
	periodTime := presentation.Sub(p.Start)
	pto := set.PTO.AsRat(set.Timescale)
	local := periodTime.AsRat(set.Timescale)
	return p, set, local.Add(pto), nil
}

// MediaToPresentation is the inverse of PresentationToMedia:
//
//	t_T = periodStart + (t_m - PTO)
func (m *Mapping) MediaToPresentation(uid int, contentType, role, lang string, media Rat) (Rat, error) {
	p, err := m.tl.byUID(uid)
	if err != nil {
		return Rat{}, err
	}
	set, err := p.findSet(contentType, role, lang)
	if err != nil {
		return Rat{}, err
	}
	pto := set.PTO.AsRat(set.Timescale)
	periodTime := media.Sub(pto).AsRat(m.tl.Timescale)
	if periodTime.Cmp(NewRat(0, m.tl.Timescale)) < 0 || periodTime.Cmp(p.Duration) > 0 {
		return Rat{}, errOutOfRange
	}
	return p.Start.Add(periodTime), nil
}

// MediaToPeriod converts media time to period-relative timeline ticks.
func (m *Mapping) MediaToPeriod(uid int, contentType, role, lang string, media Rat) (Rat, error) {
	t, err := m.MediaToPresentation(uid, contentType, role, lang, media)
	if err != nil {
		return Rat{}, err
	}
	p, err := m.tl.byUID(uid)
	if err != nil {
		return Rat{}, err
	}
	return t.Sub(p.Start), nil
}

func (tl Timeline) byUID(uid int) (*Period, error) {
	for i := range tl.Periods {
		if tl.Periods[i].UID == uid {
			return &tl.Periods[i], nil
		}
	}
	return nil, errNoPeriod
}
