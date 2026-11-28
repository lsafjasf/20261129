package viewtile

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestSyntheticFramesReconstructViewport(t *testing.T) {
	const (
		width  = 360
		height = 180
	)
	manifest := makeGridManifest(6, 3, width, height, 2, 2)
	source := makeEquirectFrame(width, height)
	dir := t.TempDir()

	for i := range manifest.Tiles {
		tile := &manifest.Tiles[i]
		rect := image.Rect(tile.X, tile.Y, tile.X+tile.Width, tile.Y+tile.Height)
		path := filepath.Join(dir, tile.ID+".png")
		writePNG(t, path, source.SubImage(rect))
		for j := range tile.Segments {
			tile.Segments[j].URI = path
		}
	}
	manifestPath := filepath.Join(dir, "manifest.json")
	writeManifest(t, manifestPath, manifest)
	loaded, err := LoadManifest(manifestPath)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	viewport := Viewport{Yaw: 15, Pitch: -10, HFOV: 100, VFOV: 70}
	request, err := SelectRequest(loaded, viewport, 0.5)
	if err != nil {
		t.Fatalf("SelectRequest: %v", err)
	}
	selected := make(map[string]bool, len(request.SelectedTiles))
	for _, id := range request.SelectedTiles {
		selected[id] = true
	}
	tileFrames := make(map[string]image.Image, len(loaded.Tiles))
	for _, tile := range loaded.Tiles {
		file, err := os.Open(tile.Segments[0].URI)
		if err != nil {
			t.Fatal(err)
		}
		frame, err := png.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		tileFrames[tile.ID] = frame
	}

	const screenWidth, screenHeight = 48, 32
	for py := 0; py < screenHeight; py++ {
		sy := 1 - 2*(float64(py)+0.5)/screenHeight
		for px := 0; px < screenWidth; px++ {
			sx := -1 + 2*(float64(px)+0.5)/screenWidth
			direction := viewport.DirectionAt(sx, sy)
			lon, lat := vecLonLat(direction)
			sourceX := int(math.Floor((lon + 180) / 360 * width))
			sourceY := int(math.Floor((90 - lat) / 180 * height))
			sourceX = clampInt(sourceX, 0, width-1)
			sourceY = clampInt(sourceY, 0, height-1)

			tile, ok := tileAtPixel(loaded, sourceX, sourceY)
			if !ok {
				t.Fatalf("screen pixel (%d,%d) has no tile", px, py)
			}
			if !selected[tile.ID] {
				t.Fatalf("screen pixel (%d,%d) needs unselected tile %s", px, py, tile.ID)
			}
			frame := tileFrames[tile.ID]
			got := color.RGBAModel.Convert(frame.At(sourceX-tile.X, sourceY-tile.Y)).(color.RGBA)
			want := source.RGBAAt(sourceX, sourceY)
			if got != want {
				t.Fatalf("tile %s pixel (%d,%d) = %v, want %v",
					tile.ID, sourceX, sourceY, got, want)
			}
		}
	}
}

func makeEquirectFrame(width, height int) *image.RGBA {
	frame := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			frame.SetRGBA(x, y, color.RGBA{
				R: uint8((x*7 + y*3) % 256),
				G: uint8((x*13 + y*5) % 256),
				B: uint8((x/10*37 + y/10*19) % 256),
				A: 255,
			})
		}
	}
	return frame
}

func tileAtPixel(manifest *Manifest, x, y int) (Tile, bool) {
	for _, tile := range manifest.Tiles {
		if x >= tile.X && x < tile.X+tile.Width &&
			y >= tile.Y && y < tile.Y+tile.Height {
			return tile, true
		}
	}
	return Tile{}, false
}

func writePNG(t *testing.T, path string, image image.Image) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, image); err != nil {
		t.Fatal(err)
	}
}

func writeManifest(t *testing.T, path string, manifest *Manifest) {
	t.Helper()
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
