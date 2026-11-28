// Package menu maps Blu-ray menu options (audio/subtitle selections)
// down to STN_table entries and the real PIDs inside the M2TS clip,
// and blocks submission when the mapping is ambiguous or broken.
package menu

import (
	"fmt"

	"bdstn/internal/m2ts"
	"bdstn/internal/mpls"
)

// Severity ranks a validation issue.
type Severity int

const (
	Warning Severity = iota
	Block            // must stop menu submission
)

func (s Severity) String() string {
	if s == Block {
		return "BLOCK"
	}
	return "WARN"
}

// Issue is a single validation finding.
type Issue struct {
	Severity Severity
	Message  string
}

// Option is one selectable menu row bound to an underlying stream.
type Option struct {
	Kind       mpls.StreamKind
	MenuIndex  int    // index shown in the menu (0-based, per kind)
	Language   string // authoritative language after cross-check
	STNIndex   int    // index inside the STN_table kind group
	PID        uint16 // PID inside the M2TS clip
	CodingType byte
	Default    bool // first STN entry of the kind (player fallback)
}

// Mapping is the resolved menu for one PlayItem.
type Mapping struct {
	ClipFile string
	Options  []Option
	Issues   []Issue
}

// Submittable reports whether the menu may be submitted: no Block issues.
func (m *Mapping) Submittable() bool {
	for _, is := range m.Issues {
		if is.Severity == Block {
			return false
		}
	}
	return true
}

func (m *Mapping) block(format string, args ...any) {
	m.Issues = append(m.Issues, Issue{Block, fmt.Sprintf(format, args...)})
}

func (m *Mapping) warn(format string, args ...any) {
	m.Issues = append(m.Issues, Issue{Warning, fmt.Sprintf(format, args...)})
}

// menuKinds are the STN groups that surface as user-selectable menus.
var menuKinds = []mpls.StreamKind{mpls.KindAudio, mpls.KindSubtitle}

// Build resolves every PlayItem of the playlist against its clip's
// program map. resolve returns the PMT for a clip file name (e.g.
// "00001"); it may be nil to skip PMT cross-checks.
func Build(pl *mpls.Playlist, resolve func(clip string) (*m2ts.ProgramMap, error)) ([]*Mapping, error) {
	var out []*Mapping
	for _, item := range pl.PlayItems {
		m := &Mapping{ClipFile: item.ClipFile}
		var pm *m2ts.ProgramMap
		if resolve != nil {
			var err error
			pm, err = resolve(item.ClipFile)
			if err != nil {
				m.block("clip %s: cannot load program map: %v", item.ClipFile, err)
			}
		}
		for _, kind := range menuKinds {
			m.mapKind(&item, kind, pm)
		}
		out = append(out, m)
	}
	return out, nil
}

func (m *Mapping) mapKind(item *mpls.PlayItem, kind mpls.StreamKind, pm *m2ts.ProgramMap) {
	streams := item.STN.ByKind(kind)
	seenLang := map[string]int{}
	for _, s := range streams {
		opt := Option{
			Kind:       kind,
			MenuIndex:  len(m.optionsOf(kind)),
			Language:   s.Attrs.Language,
			STNIndex:   s.Index,
			PID:        s.Entry.PID,
			CodingType: s.Attrs.CodingType,
			Default:    s.Default,
		}
		m.Options = append(m.Options, opt)

		lang := s.Attrs.Language
		if lang == "" {
			m.warn("clip %s: %s stream #%d (PID 0x%04X) has no language in STN attributes",
				item.ClipFile, kind, s.Index, s.Entry.PID)
		} else if prev, dup := seenLang[lang]; dup {
			m.block("clip %s: duplicate %s language %q (STN #%d and #%d): menu option is ambiguous",
				item.ClipFile, kind, lang, prev, s.Index)
		} else {
			seenLang[lang] = s.Index
		}

		if pm == nil {
			continue
		}
		if !pm.HasPID(s.Entry.PID) {
			m.block("clip %s: %s stream #%d references PID 0x%04X missing from M2TS program map",
				item.ClipFile, kind, s.Index, s.Entry.PID)
			continue
		}
		if pmtLang, ok := pm.LanguageFor(s.Entry.PID); ok && pmtLang != "" && lang != "" && pmtLang != lang {
			m.block("clip %s: %s stream #%d language mismatch: STN says %q, PMT descriptor says %q (PID 0x%04X)",
				item.ClipFile, kind, s.Index, lang, pmtLang, s.Entry.PID)
		}
	}
}

func (m *Mapping) optionsOf(kind mpls.StreamKind) []Option {
	var out []Option
	for _, o := range m.Options {
		if o.Kind == kind {
			out = append(out, o)
		}
	}
	return out
}
