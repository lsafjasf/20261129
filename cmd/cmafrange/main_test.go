package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testBox(typ string, payload int) []byte {
	out := make([]byte, 8+payload)
	binary.BigEndian.PutUint32(out[:4], uint32(len(out)))
	copy(out[4:8], typ)
	return out
}

func testMedia() []byte {
	var out []byte
	out = append(out, testBox("ftyp", 8)...)
	out = append(out, testBox("moov", 16)...)
	out = append(out, testBox("moof", 8)...)
	out = append(out, testBox("mdat", 16)...)
	out = append(out, testBox("moof", 12)...)
	out = append(out, testBox("mdat", 24)...)
	return out
}

func TestRunRepairsManifestWithoutTouchingMedia(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "playlist.m3u8")
	mediaPath := filepath.Join(dir, "media.mp4")
	outPath := filepath.Join(dir, "fixed.m3u8")
	media := testMedia()
	if err := os.WriteFile(mediaPath, media, 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := strings.Join([]string{
		"#EXTM3U",
		"#EXT-X-BYTERANGE:200@0",
		"media.mp4",
		"#EXT-X-BYTERANGE:16@100",
		"media.mp4",
		"#EXT-X-ENDLIST",
		"",
	}, "\n")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o640); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code, err := run([]string{
		"-manifest", manifestPath,
		"-media", mediaPath,
		"-fix",
		"-out", outPath,
		"-json",
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}
	if code != 0 {
		t.Fatalf("run code = %d, stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), `"media_unchanged": true`) {
		t.Fatalf("JSON does not record media safety: %s", stdout.String())
	}
	gotMedia, err := os.ReadFile(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotMedia, media) {
		t.Fatal("CLI modified media payload")
	}
	fixed, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"#EXTM3U",
		"#EXT-X-BYTERANGE:40@40",
		"media.mp4",
		"#EXT-X-BYTERANGE:52@80",
		"media.mp4",
		"#EXT-X-ENDLIST",
		"",
	}, "\n")
	if string(fixed) != want {
		t.Fatalf("fixed manifest:\n%s\nwant:\n%s", fixed, want)
	}
}

func TestRunRefusesToOverwriteMedia(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "playlist.m3u8")
	mediaPath := filepath.Join(dir, "media.mp4")
	media := testMedia()
	if err := os.WriteFile(mediaPath, media, 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := "#EXTM3U\n#EXT-X-BYTERANGE:16@0\nmedia.mp4\n"
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code, err := run([]string{
		"-manifest", manifestPath,
		"-media", mediaPath,
		"-fix",
		"-out", mediaPath,
	}, &stdout, &stderr)
	if err == nil || code == 0 {
		t.Fatalf("run unexpectedly accepted media output, code=%d err=%v", code, err)
	}
	gotMedia, readErr := os.ReadFile(mediaPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(gotMedia, media) {
		t.Fatal("refused output still modified media payload")
	}
}
