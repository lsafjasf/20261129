package hrtfinterp

import "math"

// Neighborhood selects the four table samples surrounding (azimuth, el).
//
// Azimuth is circular: a request past the last sampled azimuth wraps to the
// first sample, so e.g. 350 deg on a 0..330 grid interpolates 330 -> 0(+360).
// Elevation is a bounded interval: requests outside the table clamp to the
// nearest edge row and ElFrac becomes 0 there.
func (t *Table) Neighborhood(azimuth, elevation float64) Neighborhood {
	az := wrapDeg(azimuth)

	lo := 0
	for lo+1 < len(t.Azimuths) && t.Azimuths[lo+1] <= az {
		lo++
	}
	hi := lo + 1

	var azFrac float64
	azLo := t.Azimuths[lo]
	azHi := t.Azimuths[mod(hi, len(t.Azimuths))]
	if lo == len(t.Azimuths)-1 {
		// Wrap interval: treat the first azimuth as sitting at +360 deg.
		azHi = t.Azimuths[0] + 360
		azFrac = (az - azLo) / (azHi - azLo)
	} else {
		azFrac = (az - azLo) / (azHi - azLo)
	}

	elo := 0
	for elo+1 < len(t.Elevations) && t.Elevations[elo+1] <= elevation {
		elo++
	}
	ehi := elo + 1

	elLo := t.Elevations[elo]
	var elFrac, elHiVal float64
	if elevation <= t.Elevations[0] {
		elo = 0
		elLo = t.Elevations[0]
		elHiVal = elLo
		elFrac = 0
	} else if elo == len(t.Elevations)-1 {
		elHiVal = elLo
		elFrac = 0
	} else {
		elHiVal = t.Elevations[ehi]
		elFrac = (elevation - elLo) / (elHiVal - elLo)
	}

	n := Neighborhood{
		AzFrac: azFrac,
		ElFrac: elFrac,
		AzLo:   azLo,
		AzHi:   wrapDeg(azHi),
		ElLo:   elLo,
		ElHi:   elHiVal,
	}
	n.LoElLoAz = t.sampleAt(lo, elo)
	n.LoElHiAz = t.sampleAt(hi, elo)
	n.HiElLoAz = t.sampleAt(lo, clamp(ehi, 0, len(t.Elevations)-1))
	n.HiElHiAz = t.sampleAt(hi, clamp(ehi, 0, len(t.Elevations)-1))
	return n
}

func wrapDeg(a float64) float64 {
	a = math.Mod(a, 360)
	if a < 0 {
		a += 360
	}
	return a
}
