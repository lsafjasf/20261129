package cmafswitch

import (
	"fmt"
	"path/filepath"
)

// AnalyzeManifestFile loads a manifest and resolves init paths relative to the
// manifest's directory.
func AnalyzeManifestFile(path string) (Report, error) {
	manifest, err := LoadManifest(path)
	if err != nil {
		return Report{}, err
	}
	return AnalyzeManifest(manifest, filepath.Dir(path))
}

// AnalyzeManifest loads every init fragment and checks representation
// declarations before comparing all representation pairs.
func AnalyzeManifest(manifest Manifest, baseDir string) (Report, error) {
	if len(manifest.Representations) < 2 {
		return Report{}, fmt.Errorf("a switching set needs at least two representations")
	}
	seen := make(map[string]bool, len(manifest.Representations))
	representations := make([]Representation, 0, len(manifest.Representations))
	for _, spec := range manifest.Representations {
		if seen[spec.ID] {
			return Report{}, fmt.Errorf("duplicate representation id %q", spec.ID)
		}
		seen[spec.ID] = true
		representation, err := LoadRepresentation(spec, baseDir)
		if err != nil {
			return Report{}, err
		}
		representations = append(representations, representation)
	}
	return AnalyzeRepresentations(manifest.SwitchingSet, representations)
}

// AnalyzeRepresentations checks already-loaded init fragments. It is exported
// for callers that store segment bytes themselves rather than on disk.
func AnalyzeRepresentations(switchingSet string, representations []Representation) (Report, error) {
	if len(representations) < 2 {
		return Report{}, fmt.Errorf("a switching set needs at least two representations")
	}
	seen := make(map[string]bool, len(representations))
	for _, representation := range representations {
		if representation.ID == "" {
			return Report{}, fmt.Errorf("representation has an empty id")
		}
		if seen[representation.ID] {
			return Report{}, fmt.Errorf("duplicate representation id %q", representation.ID)
		}
		seen[representation.ID] = true
	}
	report := Report{
		SwitchingSet:    switchingSet,
		Valid:           true,
		Representations: make([]RepresentationResult, 0, len(representations)),
	}
	for _, representation := range representations {
		check := checkRepresentation(representation)
		if !check.Valid {
			report.Valid = false
		}
		report.Representations = append(report.Representations, check)
	}
	for i := 0; i < len(representations); i++ {
		for j := i + 1; j < len(representations); j++ {
			pair := comparePair(representations[i], representations[j])
			if !pair.Compatible {
				report.Valid = false
			}
			report.Pairs = append(report.Pairs, pair)
		}
	}
	return report, nil
}
