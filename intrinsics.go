package volcal

import (
	"fmt"
	"math"
)

type observationWork struct {
	marker     string
	pixel      Vec2
	bearing    Vec3
	confidence float64
	hasNorm    bool
}

type cameraWork struct {
	input        *CameraInput
	k            Intrinsics
	obs          []observationWork
	markers      []string
	duplicateObs []string
}

func resolveIntrinsics(c CameraInput) (Intrinsics, error) {
	var k Intrinsics
	in := c.Intrinsics
	if in != nil {
		k.FX, k.FY = in.FX, in.FY
		k.CX, k.CY = in.CX, in.CY
		k.Source = "explicit"
	}
	fov := c.HorizontalFOVDeg
	if in != nil && in.HorizontalFOVDeg > 0 {
		fov = in.HorizontalFOVDeg
	}
	if k.FX <= 0 && k.FY > 0 {
		k.FX = k.FY
	}
	if k.FY <= 0 && k.FX > 0 {
		k.FY = k.FX
	}
	if k.FX <= 0 || k.FY <= 0 {
		if fov <= 0 || fov >= 179.9 || c.Width <= 0 {
			return Intrinsics{}, fmt.Errorf("focal length unavailable: supply intrinsics.fx/fy or horizontal_fov_deg and width")
		}
		k.FX = float64(c.Width) / 2 / math.Tan(fov*math.Pi/360)
		k.FY = k.FX
		k.Source = "horizontal_fov"
	} else if k.Source == "" {
		k.Source = "explicit"
	}
	if k.CX == 0 {
		if c.Width <= 0 {
			return Intrinsics{}, fmt.Errorf("principal point cx is zero and width is unavailable")
		}
		k.CX = float64(c.Width) / 2
	}
	if k.CY == 0 {
		if c.Height <= 0 {
			return Intrinsics{}, fmt.Errorf("principal point cy is zero and height is unavailable")
		}
		k.CY = float64(c.Height) / 2
	}
	if !isFinite(k.FX) || !isFinite(k.FY) || !isFinite(k.CX) || !isFinite(k.CY) {
		return Intrinsics{}, fmt.Errorf("intrinsics contain a non-finite value")
	}
	if k.FX <= 0 || k.FY <= 0 {
		return Intrinsics{}, fmt.Errorf("focal lengths must be positive")
	}
	return k, nil
}

func buildCameraWork(c *CameraInput, markerIDs map[string]bool) (*cameraWork, error) {
	k, err := resolveIntrinsics(*c)
	if err != nil {
		return nil, err
	}
	w := &cameraWork{input: c, k: k}
	seen := make(map[string]bool)
	for _, o := range c.Observations {
		if !markerIDs[o.Marker] {
			return nil, fmt.Errorf("observation references unknown marker %q", o.Marker)
		}
		if seen[o.Marker] {
			w.duplicateObs = append(w.duplicateObs, o.Marker)
			continue
		}
		p := Vec2{o.U, o.V}
		if !p.IsFinite() {
			return nil, fmt.Errorf("observation for marker %q is non-finite", o.Marker)
		}
		b, ok := k.normalized(p)
		conf := o.Confidence
		if conf <= 0 {
			conf = 1
		}
		w.obs = append(w.obs, observationWork{
			marker:     o.Marker,
			pixel:      p,
			bearing:    b,
			confidence: conf,
			hasNorm:    ok,
		})
		seen[o.Marker] = true
		w.markers = append(w.markers, o.Marker)
	}
	return w, nil
}

func markerMap(markers []MarkerInput) (map[string]*MarkerInput, error) {
	out := make(map[string]*MarkerInput, len(markers))
	for i := range markers {
		m := &markers[i]
		if m.ID == "" {
			return nil, fmt.Errorf("marker %d has no id", i)
		}
		if _, ok := out[m.ID]; ok {
			return nil, fmt.Errorf("duplicate marker id %q", m.ID)
		}
		if m.Position != nil && !m.Position.IsFinite() {
			return nil, fmt.Errorf("marker %q has a non-finite position", m.ID)
		}
		out[m.ID] = m
	}
	return out, nil
}
