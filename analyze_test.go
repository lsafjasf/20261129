package cmafswitch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadedRep(t *testing.T, id string, data []byte, expect Expectations) Representation {
	t.Helper()
	info, err := ParseInit(data)
	if err != nil {
		t.Fatal(err)
	}
	info.Path = id + "-init.mp4"
	return Representation{ID: id, InitPath: info.Path, Expect: expect, Init: info, raw: data}
}

func TestAudioTrackIsSkippedWithoutParsingItsSampleEntry(t *testing.T) {
	data := makeInit(t, initFixture{})
	top, err := topLevelBoxes(data)
	if err != nil {
		t.Fatal(err)
	}
	var moov box
	for _, candidate := range top {
		if candidate.typ == "moov" {
			moov = candidate
		}
	}
	audioTkhd := fullBox("tkhd", 0, 3, tkhdPayload(2, 0, 0))
	audioMdhd := fullBox("mdhd", 0, 0, mdhdPayload(48000))
	audioHdlr := fullBox("hdlr", 0, 0, hdlrPayloadType("soun"))
	audioTrak := makeBox("trak", concat(audioTkhd, makeBox("mdia", concat(audioHdlr, audioMdhd))))
	newMoov := makeBox("moov", append(moov.payload(), audioTrak...))
	ftyp := makeBox("ftyp", concat([]byte("iso6"), be32(0), []byte("iso6cmfc")))
	withAudio := concat(ftyp, newMoov)

	info, err := ParseInit(withAudio)
	if err != nil {
		t.Fatal(err)
	}
	if info.Track.ID != 1 || info.Track.Handler != "vide" {
		t.Fatalf("selected track = %+v", info.Track)
	}
}

func TestReusedInitWithDifferentDeclaredProfiles(t *testing.T) {
	data := makeInit(t, initFixture{})
	a := loadedRep(t, "high", data, Expectations{Codec: "avc1.640028"})
	b := loadedRep(t, "main", data, Expectations{Codec: "avc1.4d4028"})

	report, err := AnalyzeRepresentations("video", []Representation{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if report.Valid {
		t.Fatal("reused init with different declared profiles must be rejected")
	}
	if !report.Representations[0].Valid || report.Representations[1].Valid {
		t.Fatalf("unexpected declaration verdicts: %+v", report.Representations)
	}
	pair := report.Pairs[0]
	if pair.Compatible {
		t.Fatal("pair must be incompatible")
	}
	if len(pair.Differences) != 1 || pair.Differences[0].Field != "codec.profile" {
		t.Fatalf("expected one minimal codec.profile difference, got %+v", pair.Differences)
	}
	if !hasRejection(pair.Rejections, ReasonProfileMismatch) {
		t.Fatalf("missing %s: %+v", ReasonProfileMismatch, pair.Rejections)
	}
	if !hasRejection(pair.Rejections, ReasonInitReused) {
		t.Fatalf("missing %s: %+v", ReasonInitReused, pair.Rejections)
	}
}

func TestDistinctInitProfiles(t *testing.T) {
	a := loadedRep(t, "high", makeInit(t, initFixture{profile: 100}), Expectations{})
	b := loadedRep(t, "main", makeInit(t, initFixture{profile: 77}), Expectations{})
	report, err := AnalyzeRepresentations("video", []Representation{a, b})
	if err != nil {
		t.Fatal(err)
	}
	pair := report.Pairs[0]
	wantFields := []string{"codec.profile", "initFragment.sha256"}
	for _, field := range wantFields {
		if !hasDifference(pair.Differences, field) {
			t.Fatalf("missing difference %s: %+v", field, pair.Differences)
		}
	}
	if len(pair.Differences) != len(wantFields) {
		t.Fatalf("expected only %v, got %+v", wantFields, pair.Differences)
	}
}

func TestPerFieldRejections(t *testing.T) {
	tests := []struct {
		name  string
		edit  func(*initFixture)
		field string
		code  string
	}{
		{
			name: "track id", edit: func(f *initFixture) { f.trackID = 2 },
			field: "track.id", code: ReasonTrackMismatch,
		},
		{
			name: "timescale", edit: func(f *initFixture) { f.timescale = 1000 },
			field: "timescale", code: ReasonTimescaleMismatch,
		},
		{
			name: "resolution", edit: func(f *initFixture) { f.width = 1280; f.height = 720 },
			field: "resolution", code: ReasonResolutionMismatch,
		},
		{
			name: "level", edit: func(f *initFixture) { f.level = 31 },
			field: "codec.level", code: ReasonLevelMismatch,
		},
	}
	baseData := makeInit(t, initFixture{})
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture{}
			tc.edit(&f)
			a := loadedRep(t, "a", baseData, Expectations{})
			b := loadedRep(t, "b", makeInit(t, f), Expectations{})
			report, err := AnalyzeRepresentations("video", []Representation{a, b})
			if err != nil {
				t.Fatal(err)
			}
			pair := report.Pairs[0]
			if !hasDifference(pair.Differences, tc.field) {
				t.Fatalf("missing %s: %+v", tc.field, pair.Differences)
			}
			if !hasRejection(pair.Rejections, tc.code) {
				t.Fatalf("missing %s: %+v", tc.code, pair.Rejections)
			}
		})
	}
}

func TestCompatibleSharedInit(t *testing.T) {
	data := makeInit(t, initFixture{})
	a := loadedRep(t, "a", data, Expectations{Codec: "avc1.640028"})
	b := loadedRep(t, "b", data, Expectations{Codec: "avc1.640028"})
	report, err := AnalyzeRepresentations("video", []Representation{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid || !report.Pairs[0].Compatible {
		t.Fatalf("expected compatible shared init: %+v", report)
	}
}

func TestDifferentInitBytesRejectedEvenWhenSemanticallyEqual(t *testing.T) {
	base := makeInit(t, initFixture{})
	other := concat(makeBox("free", []byte{0, 0, 0, 0}), base)
	a := loadedRep(t, "a", base, Expectations{})
	b := loadedRep(t, "b", other, Expectations{})
	report, err := AnalyzeRepresentations("video", []Representation{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if report.Valid {
		t.Fatal("different init bytes cannot be reused without reinitialization")
	}
	if len(report.Pairs[0].Differences) != 1 || report.Pairs[0].Differences[0].Field != "initFragment.sha256" {
		t.Fatalf("unexpected differences: %+v", report.Pairs[0].Differences)
	}
}

func TestAnalyzeManifestFileEndToEnd(t *testing.T) {
	dir := t.TempDir()
	initData := makeInit(t, initFixture{})
	if err := os.WriteFile(filepath.Join(dir, "shared-init.mp4"), initData, 0o644); err != nil {
		t.Fatal(err)
	}
	timescale := uint32(90000)
	resolution := Resolution{Width: 1920, Height: 1080}
	manifest := Manifest{
		SwitchingSet: "video",
		Representations: []RepresentationSpec{
			{
				ID: "high", Init: "shared-init.mp4", Codec: "avc1.640028",
				Track:      &TrackExpectation{ID: uint32Ptr(1), Handler: "vide"},
				Timescale:  &timescale,
				Resolution: &resolution,
			},
			{
				ID: "main", Init: "shared-init.mp4", Codec: "avc1.4d4028",
				Track:      &TrackExpectation{ID: uint32Ptr(1), Handler: "vide"},
				Timescale:  &timescale,
				Resolution: &resolution,
			},
		},
	}
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "switching-set.json")
	if err := os.WriteFile(manifestPath, manifestData, 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := AnalyzeManifestFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if report.Valid || report.Pairs[0].Compatible {
		t.Fatalf("reused init must be rejected: %+v", report)
	}
}

func uint32Ptr(value uint32) *uint32 {
	return &value
}

func hasDifference(diffs []Difference, field string) bool {
	for _, diff := range diffs {
		if diff.Field == field {
			return true
		}
	}
	return false
}

func hasRejection(rejections []Rejection, code string) bool {
	for _, rejection := range rejections {
		if strings.EqualFold(rejection.Code, code) {
			return true
		}
	}
	return false
}
