package cmafswitch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Manifest is the input accepted by the CLI and AnalyzeManifest.
type Manifest struct {
	SwitchingSet    string               `json:"switchingSet"`
	Representations []RepresentationSpec `json:"representations"`
}

// RepresentationSpec describes one representation. Declared fields are optional
// but are required to detect an init fragment that was reused for a different
// profile: the same bytes always parse to the same profile.
type RepresentationSpec struct {
	ID           string            `json:"id"`
	Init         string            `json:"init,omitempty"`
	InitFragment string            `json:"initFragment,omitempty"`
	Track        *TrackExpectation `json:"track,omitempty"`
	Codec        string            `json:"codec,omitempty"`
	Timescale    *uint32           `json:"timescale,omitempty"`
	Resolution   *Resolution       `json:"resolution,omitempty"`
}

// TrackExpectation is an optional declaration from a manifest (for example an
// MPD or a CMS record) that should match the parsed tkhd/hdlr values.
type TrackExpectation struct {
	ID      *uint32 `json:"id,omitempty"`
	Handler string  `json:"handler,omitempty"`
}

// Expectations normalizes the optional declaration fields.
type Expectations struct {
	TrackID    *uint32     `json:"trackId,omitempty"`
	Handler    string      `json:"handler,omitempty"`
	Codec      string      `json:"codec,omitempty"`
	Timescale  *uint32     `json:"timescale,omitempty"`
	Resolution *Resolution `json:"resolution,omitempty"`
}

// Representation is a loaded init fragment plus the optional declaration.
type Representation struct {
	ID       string       `json:"id"`
	InitPath string       `json:"initPath"`
	Expect   Expectations `json:"expectations,omitempty"`
	Init     InitInfo     `json:"init"`
	raw      []byte
}

func (spec RepresentationSpec) initPath() string {
	if strings.TrimSpace(spec.Init) != "" {
		return strings.TrimSpace(spec.Init)
	}
	return strings.TrimSpace(spec.InitFragment)
}

// LoadManifest reads and validates a JSON manifest. Init paths are interpreted
// relative to the manifest file's directory.
func LoadManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode manifest: %w", err)
	}
	return manifest, nil
}

// LoadRepresentation parses one init fragment. baseDir may be empty when the
// init path is absolute.
func LoadRepresentation(spec RepresentationSpec, baseDir string) (Representation, error) {
	if strings.TrimSpace(spec.ID) == "" {
		return Representation{}, fmt.Errorf("representation has an empty id")
	}
	initPath := spec.initPath()
	if initPath == "" {
		return Representation{}, fmt.Errorf("representation %q has no init path", spec.ID)
	}
	resolved := initPath
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(baseDir, resolved)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return Representation{}, fmt.Errorf("read init for representation %q: %w", spec.ID, err)
	}
	info, err := ParseInit(data)
	if err != nil {
		return Representation{}, fmt.Errorf("representation %q: %w", spec.ID, err)
	}
	info.Path = initPath

	expect := Expectations{
		Codec:      strings.TrimSpace(spec.Codec),
		Timescale:  spec.Timescale,
		Resolution: spec.Resolution,
	}
	if spec.Track != nil {
		expect.TrackID = spec.Track.ID
		expect.Handler = strings.TrimSpace(spec.Track.Handler)
	}
	return Representation{
		ID:       strings.TrimSpace(spec.ID),
		InitPath: initPath,
		Expect:   expect,
		Init:     info,
		raw:      data,
	}, nil
}

// NewRepresentation builds a representation from init bytes already in memory.
func NewRepresentation(id, initPath string, data []byte, expect Expectations) (Representation, error) {
	info, err := ParseInit(data)
	if err != nil {
		return Representation{}, err
	}
	info.Path = initPath
	return Representation{
		ID: strings.TrimSpace(id), InitPath: initPath, Expect: expect, Init: info, raw: data,
	}, nil
}

func (r Representation) rawBytes() []byte {
	return r.raw
}
