package volcal

import (
	"fmt"
	"math"
	"sort"
)

type markerSymmetry struct {
	Rotation Mat3
	Center   Vec3
	Mapping  map[string]string
	IDs      []string
}

func detectAmbiguities(cw *cameraWork, corr []correspondence, cands []PoseCandidate, mmap map[string]*MarkerInput, opts Options) []Ambiguity {
	var out []Ambiguity
	if len(cw.duplicateObs) > 0 {
		out = append(out, Ambiguity{
			Kind:     "repeated_symmetry",
			Message:  "the same marker ID was detected more than once in this frame",
			Blocking: true,
			Markers:  uniqueStrings(cw.duplicateObs),
		})
	}
	var mirroredMarkers []string
	var signMarkers []string
	for _, o := range cw.obs {
		if o.marker == "" {
			continue
		}
		obs := findObservation(cw.input.Observations, o.marker)
		if obs == nil {
			continue
		}
		if obs.Mirrored {
			mirroredMarkers = append(mirroredMarkers, o.marker)
		}
		expected := mmap[o.marker]
		if expected != nil && expected.Symbol != "" && obs.Symbol != "" && expected.Symbol != obs.Symbol {
			signMarkers = append(signMarkers, o.marker)
		}
	}
	if len(mirroredMarkers) > 0 {
		out = append(out, Ambiguity{
			Kind:     "mirror",
			Message:  "detector reports mirrored marker readings; a reflected pose cannot be accepted automatically",
			Blocking: true,
			Markers:  uniqueStrings(mirroredMarkers),
		})
	}
	if len(signMarkers) > 0 {
		out = append(out, Ambiguity{
			Kind:     "sign",
			Message:  "observed marker symbol has a different polarity/identity from the marker map",
			Blocking: true,
			Markers:  uniqueStrings(signMarkers),
		})
	}

	visible := make(map[string]bool)
	symbolOwners := make(map[string][]string)
	var world []Vec3
	var ids []string
	for _, c := range corr {
		if visible[c.marker] {
			continue
		}
		visible[c.marker] = true
		ids = append(ids, c.marker)
		world = append(world, c.world)
		if m := mmap[c.marker]; m != nil && m.Symbol != "" {
			symbolOwners[m.Symbol] = append(symbolOwners[m.Symbol], c.marker)
		}
	}
	var repeatedSymbols []string
	for symbol, owners := range symbolOwners {
		if len(owners) > 1 {
			repeatedSymbols = append(repeatedSymbols, symbol)
		}
	}
	sort.Strings(repeatedSymbols)
	if len(repeatedSymbols) > 0 {
		out = append(out, Ambiguity{
			Kind:     "repeated_symmetry",
			Message:  fmt.Sprintf("marker symbols are repeated (%s); symmetric labels cannot be resolved from centres alone", joinLimited(repeatedSymbols, 4)),
			Blocking: true,
			Markers:  ids,
		})
	}
	for _, id := range ids {
		if m := mmap[id]; m != nil && m.Symmetry > 1 {
			out = append(out, Ambiguity{
				Kind:     "repeated_symmetry",
				Message:  fmt.Sprintf("marker %s declares a %d-fold rotational symmetry; centre-only observations do not resolve its orientation", id, m.Symmetry),
				Blocking: false,
				Markers:  []string{id},
			})
			break
		}
	}

	syms := markerLayoutSymmetries(world, ids, 1e-6)
	if len(syms) > 0 {
		blocking := len(repeatedSymbols) > 0 || hasBlankOrMissingSymbol(ids, mmap)
		sort.Strings(syms[0].IDs)
		out = append(out, Ambiguity{
			Kind: "repeated_symmetry",
			Message: fmt.Sprintf("marker layout has a non-identity isometry mapping %d visible markers (%s)",
				len(syms[0].Mapping), joinLimited(syms[0].IDs, 6)),
			Blocking: blocking,
			Markers:  syms[0].IDs,
		})
	}

	if len(cands) > 1 {
		ambiguities := candidateAmbiguities(cands, world, opts)
		out = append(out, ambiguities...)
	}
	return dedupeAmbiguities(out)
}

func findObservation(obs []Observation, marker string) *Observation {
	for i := range obs {
		if obs[i].Marker == marker {
			return &obs[i]
		}
	}
	return nil
}

func hasBlankOrMissingSymbol(ids []string, mmap map[string]*MarkerInput) bool {
	for _, id := range ids {
		m := mmap[id]
		if m == nil || m.Symbol == "" {
			return true
		}
	}
	return false
}

func markerLayoutSymmetries(points []Vec3, ids []string, relTol float64) []markerSymmetry {
	if len(points) < 3 || len(points) != len(ids) || len(points) > 64 {
		return nil
	}
	extent := sceneExtent(points)
	tol := math.Max(1e-9, extent*relTol)
	sourceTriple := 0
	for k := 2; k < len(points); k++ {
		if triangleArea(points[0], points[1], points[k]) > tol*tol {
			sourceTriple = k
			break
		}
	}
	if sourceTriple == 0 {
		return nil
	}
	s0, s1, s2 := points[0], points[1], points[sourceTriple]
	d01 := s0.Sub(s1).Norm()
	d02 := s0.Sub(s2).Norm()
	d12 := s1.Sub(s2).Norm()
	fs, ok := triangleFrame(s0, s1, s2, tol)
	if !ok {
		return nil
	}
	seen := make(map[string]bool)
	var out []markerSymmetry
	for a := 0; a < len(points); a++ {
		if math.Abs(points[0].Sub(points[a]).Norm()-d01) > tol {
			continue
		}
		for b := 0; b < len(points); b++ {
			if a == b || math.Abs(points[a].Sub(points[b]).Norm()-d01) > tol {
				continue
			}
			for c := 0; c < len(points); c++ {
				if c == a || c == b {
					continue
				}
				if math.Abs(points[a].Sub(points[c]).Norm()-d02) > tol ||
					math.Abs(points[b].Sub(points[c]).Norm()-d12) > tol {
					continue
				}
				ft, ok := triangleFrame(points[a], points[b], points[c], tol)
				if !ok {
					continue
				}
				for _, reflected := range []bool{false, true} {
					d := Identity3()
					if reflected {
						d[8] = -1
					}
					r := ft.Mul(d).Mul(fs.Transpose())
					t := points[a].Sub(r.MulVec(s0))
					mapping, ok := applyPointSymmetry(points, ids, r, t, tol)
					if !ok {
						continue
					}
					if identityMapping(mapping, ids) {
						continue
					}
					key := mappingKey(mapping, ids)
					if seen[key] {
						continue
					}
					seen[key] = true
					var mapped []string
					for _, id := range ids {
						mapped = append(mapped, mapping[id])
					}
					sort.Strings(mapped)
					out = append(out, markerSymmetry{Rotation: r, Center: meanVec3(points), Mapping: mapping, IDs: mapped})
					if len(out) >= 8 {
						return out
					}
				}
			}
		}
	}
	return out
}

func triangleArea(a, b, c Vec3) float64 {
	return b.Sub(a).Cross(c.Sub(a)).Norm() * 0.5
}

func triangleFrame(a, b, c Vec3, tol float64) (Mat3, bool) {
	e1, ok := b.Sub(a).Unit()
	if !ok {
		return Mat3{}, false
	}
	v2 := c.Sub(a)
	e2 := v2.Sub(e1.Scale(v2.Dot(e1)))
	if e2, ok = e2.Unit(); !ok || e2.Norm() < tol {
		return Mat3{}, false
	}
	e3 := e1.Cross(e2)
	var f Mat3
	f.SetColumn(0, e1)
	f.SetColumn(1, e2)
	f.SetColumn(2, e3)
	return f, true
}

func applyPointSymmetry(points []Vec3, ids []string, r Mat3, t Vec3, tol float64) (map[string]string, bool) {
	mapping := make(map[string]string, len(points))
	used := make(map[int]bool, len(points))
	for i, p := range points {
		q := r.MulVec(p).Add(t)
		best, bestDist := -1, math.Inf(1)
		for j, target := range points {
			d := q.Sub(target).Norm()
			if d < bestDist {
				best, bestDist = j, d
			}
		}
		if best < 0 || bestDist > tol || used[best] {
			return nil, false
		}
		used[best] = true
		mapping[ids[i]] = ids[best]
	}
	return mapping, true
}

func identityMapping(mapping map[string]string, ids []string) bool {
	for _, id := range ids {
		if mapping[id] != id {
			return false
		}
	}
	return true
}

func mappingKey(mapping map[string]string, ids []string) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, id+"->"+mapping[id])
	}
	sort.Strings(parts)
	return fmt.Sprint(parts)
}

func candidateAmbiguities(cands []PoseCandidate, world []Vec3, opts Options) []Ambiguity {
	plausible := make([]PoseCandidate, 0, len(cands))
	for _, c := range cands {
		if c.Plausible {
			plausible = append(plausible, c)
		}
	}
	if len(plausible) < 2 {
		return nil
	}
	best := plausible[0]
	origin, _, _, normal, _ := inferPlaneMappingFromPoints(world)
	var out []Ambiguity
	for i := 1; i < len(plausible); i++ {
		c := plausible[i]
		if c.RMSPX > best.RMSPX*opts.AmbiguityErrorRatio+0.5*opts.ReprojectionTolerance {
			continue
		}
		angle := c.Pose.Rotation.AngularDistance(best.Pose.Rotation)
		scene := sceneExtent(world)
		shift := c.Pose.Center.Sub(best.Pose.Center).Norm()
		if angle < opts.AmbiguityAngleDeg*math.Pi/180 && shift < opts.AmbiguityTranslation*scene {
			continue
		}
		s0 := best.Pose.Center.Sub(origin).Dot(normal)
		s1 := c.Pose.Center.Sub(origin).Dot(normal)
		kind := "sign"
		msg := "two pose signs fit the same observations; depth orientation is not unique"
		if s0*s1 < 0 && math.Abs(s0) > 1e-9 && math.Abs(s1) > 1e-9 {
			kind = "mirror"
			msg = "two mirrored poses lie on opposite sides of the marker plane and both fit within tolerance"
		}
		out = append(out, Ambiguity{
			Kind:       kind,
			Message:    msg,
			Blocking:   true,
			Candidates: []string{best.ID, c.ID},
		})
	}
	return out
}

func sceneExtent(points []Vec3) float64 {
	if len(points) == 0 {
		return 1
	}
	c := meanVec3(points)
	extent := 0.0
	for _, p := range points {
		extent = math.Max(extent, p.Sub(c).Norm())
	}
	if extent < 1e-9 {
		return 1
	}
	return extent
}

func joinLimited(items []string, max int) string {
	if len(items) <= max {
		return fmt.Sprint(items)
	}
	return fmt.Sprintf("%v+%d more", items[:max], len(items)-max)
}

func dedupeAmbiguities(in []Ambiguity) []Ambiguity {
	seen := make(map[string]bool)
	out := make([]Ambiguity, 0, len(in))
	for _, a := range in {
		key := a.Kind + "|" + a.Message + "|" + fmt.Sprint(a.Candidates)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, a)
	}
	return out
}
