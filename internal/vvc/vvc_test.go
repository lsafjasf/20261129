package vvc

import (
	"bytes"
	"testing"
)

func parseSample(t *testing.T) (*Stream, *Report) {
	t.Helper()
	st, err := ParseStream(GenerateSample())
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	return st, Analyze(st)
}

func TestEBSRoundTrip(t *testing.T) {
	in := []byte{0x00, 0x00, 0x00, 0x01, 0x02, 0x03, 0x00, 0x00, 0x04}
	if got := EBSPtoRBSP(RBSPtoEBSP(in)); !bytes.Equal(got, in) {
		t.Fatalf("EBSP round trip mismatch: %x != %x", got, in)
	}
	esc := RBSPtoEBSP([]byte{0x00, 0x00, 0x00})
	if !bytes.Equal(esc, []byte{0x00, 0x00, 0x03, 0x00}) {
		t.Fatalf("emulation prevention not inserted: %x", esc)
	}
}

func TestSampleSubpics(t *testing.T) {
	st, rep := parseSample(t)
	if len(st.SPS.Subpics) != 4 {
		t.Fatalf("want 4 subpics, got %d", len(st.SPS.Subpics))
	}
	wantIDs := []uint32{10, 11, 12, 13}
	for i, id := range wantIDs {
		if st.SPS.Subpics[i].ID != id {
			t.Errorf("subpic %d: want id %d, got %d", i, id, st.SPS.Subpics[i].ID)
		}
	}
	// 2x2 grid of 5x3 CTBs.
	for i, sp := range st.SPS.Subpics {
		if sp.CtuW != 5 || sp.CtuH != 3 {
			t.Errorf("subpic %d: want 5x3 CTBs, got %dx%d", i, sp.CtuW, sp.CtuH)
		}
	}
	extractable := []bool{true, true, false, false}
	for i, v := range rep.Subpics {
		if v.Extractable != extractable[i] {
			t.Errorf("subpic %d: extractable=%v, want %v", i, v.Extractable, extractable[i])
		}
	}
}

func TestSampleGroups(t *testing.T) {
	_, rep := parseSample(t)
	if len(rep.Groups) != 3 {
		t.Fatalf("want 3 groups, got %d", len(rep.Groups))
	}
	kinds := []string{"IDR", "CRA", "GDR"}
	for i, g := range rep.Groups {
		if g.Kind != kinds[i] {
			t.Errorf("group %d: kind %s, want %s", i, g.Kind, kinds[i])
		}
		if !g.OutputOK {
			t.Errorf("group %d: should be outputtable", i)
		}
	}
	// RASL (AU 4) must be dropped; GDR refresh region (AU 5, 6) decode-only.
	if len(rep.Groups[1].Drop) != 1 || rep.Groups[1].Drop[0] != 4 {
		t.Errorf("CRA group drop = %v, want [4]", rep.Groups[1].Drop)
	}
	gdr := rep.Groups[2]
	if gdr.RecoveryPOC != 7 {
		t.Errorf("GDR recovery POC = %d, want 7", gdr.RecoveryPOC)
	}
	if len(gdr.Blocked) != 2 || gdr.Blocked[0] != 5 || gdr.Blocked[1] != 6 {
		t.Errorf("GDR group blocked = %v, want [5 6]", gdr.Blocked)
	}
	if len(gdr.Drop) != 0 {
		t.Errorf("GDR group drop = %v, want [] (refresh region kept for decode)", gdr.Drop)
	}
}

func TestSampleEntryPoints(t *testing.T) {
	st, _ := parseSample(t)
	for _, au := range st.AUs {
		for _, sh := range au.Slices {
			if sh.NumEntryPoints != 3 {
				t.Fatalf("AU %d: want 3 entry points, got %d", au.Index, sh.NumEntryPoints)
			}
			if len(sh.EntryPointOffsets) != 3 {
				t.Fatalf("AU %d: want 3 entry point offsets", au.Index)
			}
		}
	}
}

func TestSPSPPSRoundTrip(t *testing.T) {
	data := GenerateSample()
	nals, err := SplitAnnexB(data)
	if err != nil {
		t.Fatal(err)
	}
	st, err := ParseStream(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nals {
		switch n.Type {
		case NalSPS:
			rbsp, err := WriteSPS(st.SPS)
			if err != nil {
				t.Fatalf("WriteSPS: %v", err)
			}
			if !bytes.Equal(rbsp, n.RBSP) {
				t.Fatalf("SPS round trip mismatch:\n got %x\nwant %x", rbsp, n.RBSP)
			}
		case NalPPS:
			rbsp, err := WritePPS(st.PPS[0], st.SPS)
			if err != nil {
				t.Fatalf("WritePPS: %v", err)
			}
			if !bytes.Equal(rbsp, n.RBSP) {
				t.Fatalf("PPS round trip mismatch:\n got %x\nwant %x", rbsp, n.RBSP)
			}
		}
	}
}

func TestExtractRejectsConstrainedSubpics(t *testing.T) {
	st, rep := parseSample(t)
	for _, id := range []uint32{12, 13, 99} {
		if _, err := Extract(st, rep, ExtractOptions{SubpicID: id}); err == nil {
			t.Errorf("extract subpic %d: expected error", id)
		}
	}
}

func TestExtractStandaloneReparses(t *testing.T) {
	st, rep := parseSample(t)
	out, err := Extract(st, rep, ExtractOptions{SubpicID: 10, Standalone: true})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	st2, err := ParseStream(out)
	if err != nil {
		t.Fatalf("ParseStream(extracted): %v", err)
	}
	if st2.SPS.SubpicInfoPresent {
		t.Error("extracted stream still signals subpictures")
	}
	if st2.SPS.PicWidth != 640 || st2.SPS.PicHeight != 384 {
		t.Errorf("extracted size = %dx%d, want 640x384", st2.SPS.PicWidth, st2.SPS.PicHeight)
	}
	// RASL dropped: 8 AUs remain; each has exactly one slice.
	if len(st2.AUs) != 8 {
		t.Fatalf("extracted AU count = %d, want 8", len(st2.AUs))
	}
	for _, au := range st2.AUs {
		if len(au.Slices) != 1 {
			t.Errorf("AU %d: %d slices, want 1", au.Index, len(au.Slices))
		}
	}
}

func TestExtractRawKeepsAllSubpicSignalling(t *testing.T) {
	st, rep := parseSample(t)
	out, err := Extract(st, rep, ExtractOptions{SubpicID: 11, Standalone: false})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	st2, err := ParseStream(out)
	if err != nil {
		t.Fatalf("ParseStream(raw): %v", err)
	}
	if !st2.SPS.SubpicInfoPresent || len(st2.SPS.Subpics) != 4 {
		t.Error("raw extraction must keep original subpicture signalling")
	}
	for _, au := range st2.AUs {
		for _, sh := range au.Slices {
			if sh.SubpicID != 11 {
				t.Errorf("AU %d: slice with subpic id %d, want 11 only", au.Index, sh.SubpicID)
			}
		}
	}
}
