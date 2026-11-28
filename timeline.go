package trickplay

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const maxDuration = time.Duration(1<<63 - 1)

// Build creates a timeline from all rendition keyframes. Duplicate keyframe
// positions from different renditions become variants of one Entry. Positions
// are based solely on PTS, so a non-uniform GOP does not introduce drift.
func Build(renditions []Rendition, opts BuildOptions) (*Timeline, error) {
	if len(renditions) == 0 {
		return nil, fmt.Errorf("trickplay: at least one rendition is required")
	}
	if opts.Duration <= 0 {
		return nil, fmt.Errorf("trickplay: duration must be positive")
	}
	if opts.MergeWindow < 0 {
		return nil, fmt.Errorf("trickplay: merge window must not be negative")
	}

	seenRenditions := make(map[string]struct{}, len(renditions))
	candidates := make([]Variant, 0)
	var firstPTS, lastPTS time.Duration
	havePTS := false

	for i, rendition := range renditions {
		if strings.TrimSpace(rendition.ID) == "" {
			return nil, fmt.Errorf("trickplay: rendition %d has an empty ID", i)
		}
		if _, exists := seenRenditions[rendition.ID]; exists {
			return nil, fmt.Errorf("trickplay: duplicate rendition ID %q", rendition.ID)
		}
		seenRenditions[rendition.ID] = struct{}{}
		if len(rendition.Keyframes) == 0 {
			return nil, fmt.Errorf("trickplay: rendition %q has no keyframes", rendition.ID)
		}

		for j, keyframe := range rendition.Keyframes {
			width, height := keyframe.Width, keyframe.Height
			if width == 0 {
				width = rendition.Width
			}
			if height == 0 {
				height = rendition.Height
			}
			if width < 0 || height < 0 {
				return nil, fmt.Errorf(
					"trickplay: rendition %q keyframe %d has a negative size",
					rendition.ID, j,
				)
			}
			candidates = append(candidates, Variant{
				RenditionID: rendition.ID,
				PTS:         keyframe.PTS,
				DTS:         keyframe.DTS,
				Width:       width,
				Height:      height,
			})
			if !havePTS || keyframe.PTS < firstPTS {
				firstPTS = keyframe.PTS
			}
			if !havePTS || keyframe.PTS > lastPTS {
				lastPTS = keyframe.PTS
			}
			havePTS = true
		}
	}

	origin := firstPTS
	if opts.Origin != nil {
		origin = *opts.Origin
	}
	if origin > maxDuration-opts.Duration {
		return nil, fmt.Errorf("trickplay: origin plus duration overflows time.Duration")
	}
	if lastPTS < origin {
		return nil, fmt.Errorf("trickplay: no keyframes at or after the origin")
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.PTS != b.PTS {
			return a.PTS < b.PTS
		}
		if a.RenditionID != b.RenditionID {
			return a.RenditionID < b.RenditionID
		}
		if a.Width*a.Height != b.Width*b.Height {
			return a.Width*a.Height > b.Width*b.Height
		}
		return a.DTS < b.DTS
	})

	groups := make([]keyframeGroup, 0)
	endPTS := origin + opts.Duration
	for _, candidate := range candidates {
		if candidate.PTS < origin || candidate.PTS >= endPTS {
			continue
		}
		if len(groups) == 0 || !groups[len(groups)-1].canJoin(candidate, opts.MergeWindow) {
			groups = append(groups, newKeyframeGroup(candidate))
			continue
		}
		groups[len(groups)-1].add(candidate)
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("trickplay: no keyframes inside the requested timeline")
	}

	timeline := &Timeline{Origin: origin, Duration: opts.Duration}
	timeline.Entries = make([]Entry, len(groups))
	for i := range groups {
		timeline.Entries[i].MainTime = groups[i].anchor - origin
		if i+1 < len(groups) {
			timeline.Entries[i].EndTime = groups[i+1].anchor - origin
		} else {
			timeline.Entries[i].EndTime = opts.Duration
		}
		sort.Slice(groups[i].variants, func(a, b int) bool {
			va, vb := groups[i].variants[a], groups[i].variants[b]
			if va.RenditionID != vb.RenditionID {
				return va.RenditionID < vb.RenditionID
			}
			if va.Width != vb.Width {
				return va.Width > vb.Width
			}
			if va.Height != vb.Height {
				return va.Height > vb.Height
			}
			return va.DTS < vb.DTS
		})
		timeline.Entries[i].Variants = groups[i].variants
	}
	return timeline, nil
}

type keyframeGroup struct {
	anchor   time.Duration
	variants []Variant
}

func newKeyframeGroup(variant Variant) keyframeGroup {
	return keyframeGroup{anchor: variant.PTS, variants: []Variant{variant}}
}

func (g *keyframeGroup) canJoin(variant Variant, mergeWindow time.Duration) bool {
	if variant.PTS-g.anchor > mergeWindow {
		return false
	}
	for _, existing := range g.variants {
		if existing.RenditionID == variant.RenditionID {
			return existing.PTS == variant.PTS
		}
	}
	return true
}

func (g *keyframeGroup) add(variant Variant) {
	for i := range g.variants {
		existing := &g.variants[i]
		if existing.RenditionID != variant.RenditionID {
			continue
		}
		if variant.Width*variant.Height > existing.Width*existing.Height {
			*existing = variant
		}
		return
	}
	g.variants = append(g.variants, variant)
}

// Select chooses a variant for the requested output resolution. An empty
// Resolution selects the highest resolution. Otherwise the closest available
// dimensions are selected, with larger dimensions winning ties.
func (e Entry) Select(preferred Resolution) (Variant, bool) {
	if len(e.Variants) == 0 {
		return Variant{}, false
	}
	best := 0
	for i := 1; i < len(e.Variants); i++ {
		if variantBetter(e.Variants[i], e.Variants[best], preferred) {
			best = i
		}
	}
	return e.Variants[best], true
}

func variantBetter(a, b Variant, preferred Resolution) bool {
	if preferred.Width == 0 && preferred.Height == 0 {
		if a.Height != b.Height {
			return a.Height > b.Height
		}
		if a.Width != b.Width {
			return a.Width > b.Width
		}
		return a.RenditionID < b.RenditionID
	}

	da, db := resolutionDistance(a, preferred), resolutionDistance(b, preferred)
	if da != db {
		return da < db
	}
	aPixels, bPixels := a.Width*a.Height, b.Width*b.Height
	if aPixels != bPixels {
		return aPixels > bPixels
	}
	return a.RenditionID < b.RenditionID
}

func resolutionDistance(variant Variant, preferred Resolution) int64 {
	var distance int64
	if preferred.Width > 0 {
		distance += absInt64(int64(variant.Width - preferred.Width))
	}
	if preferred.Height > 0 {
		distance += absInt64(int64(variant.Height - preferred.Height))
	}
	return distance
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// At returns the latest keyframe at or before target, clamped to the first
// keyframe when target precedes the first entry. The returned MainTime is the
// selected frame's real PTS position, which is the value a UI time label must
// use.
func (tl *Timeline) At(target time.Duration, preferred Resolution) (Thumbnail, bool) {
	if tl == nil || target < 0 || target >= tl.Duration || len(tl.Entries) == 0 {
		return Thumbnail{}, false
	}
	index := sort.Search(len(tl.Entries), func(i int) bool {
		return tl.Entries[i].MainTime > target
	})
	if index > 0 {
		index--
	}
	entry := tl.Entries[index]
	variant, ok := entry.Select(preferred)
	if !ok {
		return Thumbnail{}, false
	}
	return Thumbnail{
		Variant:  variant,
		Target:   target,
		MainTime: variant.PTS - tl.Origin,
	}, true
}
