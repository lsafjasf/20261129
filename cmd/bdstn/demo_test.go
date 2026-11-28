package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteDemoDisc materializes a demo disc under /tmp/bddemo for
// manual CLI runs. Not part of CI assertions.
func TestWriteDemoDisc(t *testing.T) {
	if os.Getenv("BDSTN_DEMO") == "" {
		t.Skip("set BDSTN_DEMO=1 to write /tmp/bddemo")
	}
	root := "/tmp/bddemo"
	plDir := filepath.Join(root, "BDMV", "PLAYLIST")
	stDir := filepath.Join(root, "BDMV", "STREAM")
	if err := os.MkdirAll(plDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mplsData := buildMPLS("00001", [8]byte{0, 2, 2}, [][]byte{
		stnEntry(0x1100), audioAttrs(0x81, "eng"),
		stnEntry(0x1101), audioAttrs(0x83, "jpn"),
		stnEntry(0x1200), subAttrs("eng"),
		stnEntry(0x1201), subAttrs("jpn"),
	})
	m2tsData := buildM2TS([][]interface{}{
		{byte(0x81), uint16(0x1100), "eng"},
		{byte(0x83), uint16(0x1101), "jpn"},
		{byte(0x90), uint16(0x1200), "eng"},
		{byte(0x90), uint16(0x1201), "jpn"},
	})
	if err := os.WriteFile(filepath.Join(plDir, "00000.mpls"), mplsData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stDir, "00001.m2ts"), m2tsData, 0o644); err != nil {
		t.Fatal(err)
	}
}
