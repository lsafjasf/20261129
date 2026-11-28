package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// --- minimal fixture builders (spec-shaped, one PlayItem) ---

func stnEntry(pid uint16) []byte {
	return []byte{3, 0x01, byte(pid >> 8), byte(pid)}
}

func audioAttrs(coding byte, lang string) []byte {
	return []byte{5, coding, 0x13, lang[0], lang[1], lang[2]}
}

func subAttrs(lang string) []byte {
	return []byte{4, 0x90, lang[0], lang[1], lang[2]}
}

func buildMPLS(clip string, counts [8]byte, rows [][]byte) []byte {
	var stn []byte
	stn = append(stn, 0, 0, 0, 0)
	stn = append(stn, counts[:]...)
	stn = append(stn, make([]byte, 5)...)
	for _, r := range rows {
		stn = append(stn, r...)
	}
	binary.BigEndian.PutUint16(stn[0:2], uint16(len(stn)-2))

	var item []byte
	item = append(item, 0, 0)
	item = append(item, []byte(clip)...)
	item = append(item, []byte("M2TS")...)
	item = append(item, 0, 0, 0)
	item = append(item, make([]byte, 16)...)
	item = append(item, 0, 0)
	item = append(item, stn...)
	binary.BigEndian.PutUint16(item[0:2], uint16(len(item)-2))

	var pl []byte
	pl = append(pl, make([]byte, 6)...) // length(4) + reserved(2)
	pl = append(pl, 0, 1, 0, 0)         // 1 PlayItem, 0 SubPaths
	pl = append(pl, item...)
	binary.BigEndian.PutUint32(pl[0:4], uint32(len(pl)-4))

	out := append([]byte("MPLS0200"), 0, 0, 0, 0x14)
	out = append(out, make([]byte, 8)...)
	return append(out, pl...)
}

func tsPacket(pid uint16, section []byte) []byte {
	pkt := make([]byte, 188)
	pkt[0] = 0x47
	pkt[1] = 0x40 | byte(pid>>8)
	pkt[2] = byte(pid)
	pkt[3] = 0x10
	n := copy(pkt[5:], section)
	for i := 5 + n; i < 188; i++ {
		pkt[i] = 0xFF
	}
	return append([]byte{0, 0, 0, 0}, pkt...)
}

func buildM2TS(pids [][]interface{}) []byte {
	pat := make([]byte, 16)
	pat[0] = 0x00
	binary.BigEndian.PutUint16(pat[1:3], 0xB000|13)
	binary.BigEndian.PutUint16(pat[3:5], 1)
	pat[5] = 0xC1
	binary.BigEndian.PutUint16(pat[8:10], 1)
	binary.BigEndian.PutUint16(pat[10:12], 0xE000|0x0100)

	var es []byte
	for _, p := range pids {
		st := p[0].(byte)
		pid := p[1].(uint16)
		lang := ""
		if len(p) > 2 {
			lang = p[2].(string)
		}
		var desc []byte
		if lang != "" {
			desc = []byte{0x0A, 4, lang[0], lang[1], lang[2], 0}
		}
		row := []byte{st, 0xE0 | byte(pid>>8), byte(pid), 0xF0, byte(len(desc))}
		es = append(es, append(row, desc...)...)
	}
	secLen := 9 + 2 + len(es) + 4
	pmt := make([]byte, 3+secLen)
	pmt[0] = 0x02
	binary.BigEndian.PutUint16(pmt[1:3], 0xB000|uint16(secLen))
	binary.BigEndian.PutUint16(pmt[3:5], 1)
	pmt[5] = 0xC1
	binary.BigEndian.PutUint16(pmt[8:10], 0xE000|0x1011)
	binary.BigEndian.PutUint16(pmt[10:12], 0xF000)
	copy(pmt[12:], es)

	return append(tsPacket(0, pat), tsPacket(0x0100, pmt)...)
}

func writeDisc(t *testing.T, mplsData, m2tsData []byte) string {
	t.Helper()
	root := t.TempDir()
	plDir := filepath.Join(root, "BDMV", "PLAYLIST")
	stDir := filepath.Join(root, "BDMV", "STREAM")
	if err := os.MkdirAll(plDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "00000.mpls"), mplsData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stDir, "00001.m2ts"), m2tsData, 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(plDir, "00000.mpls")
}

func runCLI(t *testing.T, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("go", append([]string{"run", "."}, args...)...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	return string(out), code
}

func TestEndToEndOK(t *testing.T) {
	mplsData := buildMPLS("00001", [8]byte{0, 1, 1}, [][]byte{
		stnEntry(0x1100), audioAttrs(0x81, "eng"),
		stnEntry(0x1200), subAttrs("eng"),
	})
	m2tsData := buildM2TS([][]interface{}{
		{byte(0x81), uint16(0x1100), "eng"},
		{byte(0x90), uint16(0x1200), "eng"},
	})
	path := writeDisc(t, mplsData, m2tsData)
	out, code := runCLI(t, path)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, out)
	}
	if !contains(out, "RESULT: OK") || !contains(out, "default") {
		t.Errorf("output:\n%s", out)
	}
}

func TestEndToEndBlocked(t *testing.T) {
	// STN references PID 0x1109 which the clip does not contain.
	mplsData := buildMPLS("00001", [8]byte{0, 1, 0}, [][]byte{
		stnEntry(0x1109), audioAttrs(0x81, "eng"),
	})
	m2tsData := buildM2TS([][]interface{}{{byte(0x81), uint16(0x1100), "eng"}})
	path := writeDisc(t, mplsData, m2tsData)
	out, code := runCLI(t, path)
	if code != 1 {
		t.Fatalf("exit = %d, want 1\n%s", code, out)
	}
	if !contains(out, "missing from M2TS program map") || !contains(out, "BLOCKED") {
		t.Errorf("output:\n%s", out)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		func() bool {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
