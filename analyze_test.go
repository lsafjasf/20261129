package av1

import "testing"

func TestAnalyzeLegalSequenceChange(t *testing.T) {
	stream := append(testTU(
		testOBU(OBUSequenceHeader, testSequenceHeader(64, 48)),
		testOBU(OBUFrame, testFrameHeader(FrameKey, true, false, 64, 48)),
	), testTU(
		testOBU(OBUFrame, testFrameHeader(FrameInter, true, false, 64, 48)),
	)...)
	stream = append(stream, testTU(
		testOBU(OBUSequenceHeader, testSequenceHeader(128, 96)),
		testOBU(OBUFrame, testFrameHeader(FrameKey, true, false, 128, 96)),
	)...)
	stream = append(stream, testTU(
		testOBU(OBUFrame, testFrameHeader(FrameInter, true, false, 128, 96)),
	)...)

	report, err := Analyze(stream)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid() {
		t.Fatalf("unexpected issues: %+v", report.Issues)
	}
	if len(report.ParameterSets) != 2 {
		t.Fatalf("parameter sets = %d, want 2", len(report.ParameterSets))
	}
	if len(report.Frames) != 4 {
		t.Fatalf("frames = %d, want 4", len(report.Frames))
	}
	wantSizes := [][2]int{{64, 48}, {64, 48}, {128, 96}, {128, 96}}
	for i, frame := range report.Frames {
		if frame.Width != wantSizes[i][0] || frame.Height != wantSizes[i][1] {
			t.Errorf("frame %d size = %dx%d, want %dx%d",
				i, frame.Width, frame.Height, wantSizes[i][0], wantSizes[i][1])
		}
		if !frame.Valid {
			t.Errorf("frame %d is unexpectedly invalid", i)
		}
	}
	if report.Frames[2].ConfigGeneration != 2 || report.Frames[3].ConfigGeneration != 2 {
		t.Fatalf("new generation not applied per frame: %+v", report.Frames)
	}
	if len(report.Transitions) != 1 || !report.Transitions[0].Legal {
		t.Fatalf("transitions = %+v, want one legal transition", report.Transitions)
	}
	if report.Transitions[0].FromGeneration != 1 || report.Transitions[0].ToGeneration != 2 {
		t.Fatalf("transition generations = %+v", report.Transitions[0])
	}
}

func TestAnalyzeIllegalResolutionJump(t *testing.T) {
	stream := append(testTU(
		testOBU(OBUSequenceHeader, testSequenceHeader(192, 108)),
		testOBU(OBUFrame, testFrameHeader(FrameKey, true, true, 64, 48)),
	), testTU(
		testOBU(OBUFrame, testFrameHeader(FrameInter, true, true, 128, 96)),
	)...)

	report, err := Analyze(stream)
	if err != nil {
		t.Fatal(err)
	}
	if report.Valid() {
		t.Fatal("resolution jump without a key frame was accepted")
	}
	if len(report.Frames) != 2 {
		t.Fatalf("frames = %d, want 2", len(report.Frames))
	}
	if !report.Frames[0].Valid || report.Frames[1].Valid {
		t.Fatalf("frame validity = %t,%t", report.Frames[0].Valid, report.Frames[1].Valid)
	}
	if report.Frames[1].Width != 128 || report.Frames[1].Height != 96 {
		t.Fatalf("illegal frame dimensions = %dx%d", report.Frames[1].Width, report.Frames[1].Height)
	}
	if len(report.Transitions) != 1 || report.Transitions[0].Legal {
		t.Fatalf("transitions = %+v, want one illegal transition", report.Transitions)
	}
	if got := report.Issues[len(report.Issues)-1].Kind; got != IssueResolutionWithoutKey {
		t.Fatalf("issue kind = %q", got)
	}
}

func TestAnalyzeConfigChangeWithoutKeyFrame(t *testing.T) {
	stream := append(testTU(
		testOBU(OBUSequenceHeader, testSequenceHeader(64, 48)),
		testOBU(OBUFrame, testFrameHeader(FrameKey, true, false, 64, 48)),
	), testTU(
		testOBU(OBUSequenceHeader, testSequenceHeader(128, 96)),
		testOBU(OBUFrame, testFrameHeader(FrameInter, true, false, 128, 96)),
	)...)

	report, err := Analyze(stream)
	if err != nil {
		t.Fatal(err)
	}
	if report.Valid() {
		t.Fatal("configuration change without a key frame was accepted")
	}
	if len(report.Transitions) != 1 || report.Transitions[0].Legal {
		t.Fatalf("transitions = %+v, want one illegal transition", report.Transitions)
	}
	if report.Frames[1].Valid {
		t.Fatal("inter frame after a new sequence header is valid")
	}
	if got := report.Issues[len(report.Issues)-1].Kind; got != IssueConfigWithoutKeyFrame {
		t.Fatalf("issue kind = %q", got)
	}
}

func TestAnalyzeShowExistingAndReferenceSize(t *testing.T) {
	stream := append(testTU(
		testOBU(OBUSequenceHeader, testSequenceHeader(192, 108)),
		testOBU(OBUFrame, testFrameHeader(FrameKey, true, true, 64, 48)),
	), testTU(
		testOBU(OBUFrameHeader, testShowExistingHeader(0)),
	)...)
	stream = append(stream, testTU(
		testOBU(OBUFrameHeader, testInterFromRefHeader()),
	)...)

	report, err := Analyze(stream)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid() {
		t.Fatalf("unexpected issues: %+v", report.Issues)
	}
	if len(report.Frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(report.Frames))
	}
	if !report.Frames[1].ShowExistingFrame || report.Frames[1].Width != 64 ||
		report.Frames[1].Height != 48 {
		t.Fatalf("show_existing frame = %+v", report.Frames[1])
	}
	if report.Frames[2].Width != 64 || report.Frames[2].Height != 48 {
		t.Fatalf("reference-derived size = %dx%d", report.Frames[2].Width, report.Frames[2].Height)
	}
}
