package main

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/lsafjasf/20261129"
)

func TestDirectSceneWritesDiagnostics(t *testing.T) {
	dir := t.TempDir()
	colorPath := filepath.Join(dir, "color.png")
	depthPath := filepath.Join(dir, "depth.png")
	colorImg := image.NewNRGBA(image.Rect(0, 0, 16, 8))
	depthImg := image.NewGray(image.Rect(0, 0, 16, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 16; x++ {
			colorImg.SetNRGBA(x, y, color.NRGBA{R: uint8(20 + x), G: 80, B: 160, A: 255})
			depthImg.SetGray(x, y, color.Gray{Y: 100})
		}
	}
	if err := writePNG(colorPath, colorImg); err != nil {
		t.Fatal(err)
	}
	if err := writePNG(depthPath, depthImg); err != nil {
		t.Fatal(err)
	}
	left, right, target, err := directScene(directFlags{
		left: colorPath, leftDepth: depthPath,
		right: colorPath, rightDepth: depthPath,
		baseline: 0, depthScale: 0.01,
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := stereo360.InspectParallax(left, right, target, stereo360.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if a.Stats.NormalStereo != 16*8 {
		t.Fatalf("unexpected stats: %+v", a.Stats)
	}
	out := filepath.Join(dir, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeDiagnostics(out, a); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"left.png", "right.png", "labels.png", "occlusion.png", "preview.png", "report.json"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	var report cliOutput
	data, err := os.ReadFile(filepath.Join(out, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Stats.NormalStereo != 16*8 {
		t.Fatalf("report stats: %+v", report.Stats)
	}
}

func TestLoadSceneDefaultsToMeanOpticalCenter(t *testing.T) {
	dir := t.TempDir()
	colorPath := filepath.Join(dir, "color.png")
	depthPath := filepath.Join(dir, "depth.png")
	img := image.NewNRGBA(image.Rect(0, 0, 8, 4))
	depth := image.NewGray(image.Rect(0, 0, 8, 4))
	for i := range depth.Pix {
		depth.Pix[i] = 100
	}
	if err := writePNG(colorPath, img); err != nil {
		t.Fatal(err)
	}
	if err := writePNG(depthPath, depth); err != nil {
		t.Fatal(err)
	}
	cfg := `{
	  "target":{"width":8,"height":4},
	  "depth":{"scale":0.01},
	  "left":{"views":[{"image":"color.png","depth":"depth.png","center":[-0.03,0,0]}]},
	  "right":{"views":[{"image":"color.png","depth":"depth.png","center":[0.03,0,0]}]}
	}`
	cfgPath := filepath.Join(dir, "scene.json")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, target, _, _, err := loadScene(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if target.Center.X != 0 {
		t.Fatalf("mean center = %+v", target.Center)
	}
}
