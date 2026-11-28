package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateAndRequestCommands(t *testing.T) {
	manifestPath := writeTestManifest(t)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"validate", manifestPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate exit = %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "coverage: 100.0000%") ||
		!strings.Contains(stdout.String(), "result: OK") {
		t.Fatalf("unexpected validate output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	args := []string{
		"request", manifestPath,
		"-yaw=0", "-pitch=20", "-fov=60", "-vfov=20", "-time=0.5", "-json",
	}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("request exit = %d, stderr=%s", code, stderr.String())
	}
	var output requestOutput
	if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
		t.Fatalf("decode request JSON: %v\n%s", err, stdout.String())
	}
	if !output.OK || output.Audit.Missing != 0 || len(output.Request.Segments) != 2 {
		t.Fatalf("unexpected request output: %+v", output)
	}
}

func TestValidateCommandRejectsGap(t *testing.T) {
	manifestPath := writeTestManifest(t)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	tiles := manifest["tiles"].([]any)
	manifest["tiles"] = tiles[1:]
	data, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"validate", manifestPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("validate exit = %d, want 1; stdout=%s", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "INCOMPLETE") {
		t.Fatalf("unexpected validate output:\n%s", stdout.String())
	}
}

func writeTestManifest(t *testing.T) string {
	t.Helper()
	const manifest = `{
  "version": 1,
  "projection": "equirectangular",
  "width": 360,
  "height": 180,
  "duration": 2,
  "tiles": [
    {"id":"nw","x":0,"y":0,"width":180,"height":90,
     "segments":[{"start":0,"duration":2,"uri":"nw/0.m4s"}]},
    {"id":"ne","x":180,"y":0,"width":180,"height":90,
     "segments":[{"start":0,"duration":2,"uri":"ne/0.m4s"}]},
    {"id":"sw","x":0,"y":90,"width":180,"height":90,
     "segments":[{"start":0,"duration":2,"uri":"sw/0.m4s"}]},
    {"id":"se","x":180,"y":90,"width":180,"height":90,
     "segments":[{"start":0,"duration":2,"uri":"se/0.m4s"}]}
  ]
}`
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
