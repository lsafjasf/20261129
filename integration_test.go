package dnxprobe

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFFmpegDNxHRMOVAndMXF(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	inputs := []struct {
		name   string
		args   []string
		format string
		cid    uint32
		depth  int
		chroma ChromaSampling
	}{
		{
			name: "hqx.mov", format: "mov", cid: 1271, depth: 10, chroma: Chroma422,
			args: []string{"-profile:v", "dnxhr_hqx", "-pix_fmt", "yuv422p10le"},
		},
		{
			name: "444.mov", format: "mov", cid: 1270, depth: 10, chroma: Chroma444,
			args: []string{"-profile:v", "dnxhr_444", "-pix_fmt", "yuv444p10le"},
		},
		{
			name: "hq.mxf", format: "mxf", cid: 1272, depth: 8, chroma: Chroma422,
			args: []string{"-profile:v", "dnxhr_hq", "-pix_fmt", "yuv422p"},
		},
	}
	cfg := DefaultEstimateConfig()
	for _, tc := range inputs {
		t.Run(tc.format, func(t *testing.T) {
			path := filepath.Join(dir, tc.name)
			args := []string{
				"-hide_banner", "-loglevel", "error", "-y",
				"-f", "lavfi", "-i", "testsrc2=s=256x128:r=25",
				"-frames:v", "1", "-c:v", "dnxhd",
			}
			args = append(args, tc.args...)
			args = append(args, path)
			if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
				t.Skipf("ffmpeg cannot create this DNxHR sample in this environment: %v: %s", err, out)
			}
			info, err := ProbeFile(path, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if info.CID != tc.cid || info.BitDepth != tc.depth || info.ChromaSampling != tc.chroma {
				t.Fatalf("unexpected info: %+v", info)
			}
			if info.Container.CID == nil || *info.Container.CID != tc.cid {
				t.Fatalf("container CID was not independently checked: %+v", info.Container)
			}
			if tc.format == "mxf" {
				if info.Container.BitDepth == nil || *info.Container.BitDepth != tc.depth ||
					info.Container.ChromaSampling != string(tc.chroma) {
					t.Fatalf("MXF descriptor was not checked: %+v", info.Container)
				}
			}
			if info.Resource.NativeFrameBytes == 0 || info.Resource.SafePeakBytes == 0 {
				t.Fatalf("missing resource estimate: %+v", info.Resource)
			}
		})
	}
}
