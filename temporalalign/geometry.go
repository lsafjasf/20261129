package temporalalign

import "math"

type vec3 struct {
	x, y, z float64
}

func validRigidPose(pose [16]float64) bool {
	for index := 0; index < 16; index++ {
		if math.IsNaN(pose[index]) || math.IsInf(pose[index], 0) {
			return false
		}
	}
	if pose[12] != 0 || pose[13] != 0 || pose[14] != 0 || pose[15] != 1 {
		return false
	}
	for row := 0; row < 3; row++ {
		for col := row; col < 3; col++ {
			dot := 0.0
			for k := 0; k < 3; k++ {
				dot += pose[row*4+k] * pose[col*4+k]
			}
			expected := 0.0
			if row == col {
				expected = 1
			}
			if math.Abs(dot-expected) > 1e-6 {
				return false
			}
		}
	}
	return true
}

func mat4Mul(a, b [16]float64) [16]float64 {
	var out [16]float64
	for row := 0; row < 4; row++ {
		for col := 0; col < 4; col++ {
			for k := 0; k < 4; k++ {
				out[row*4+col] += a[row*4+k] * b[k*4+col]
			}
		}
	}
	return out
}

func inverseRigidPose(pose [16]float64) ([16]float64, bool) {
	var inv [16]float64
	if !validRigidPose(pose) {
		return inv, false
	}
	for row := 0; row < 3; row++ {
		for col := 0; col < 3; col++ {
			inv[row*4+col] = pose[col*4+row]
		}
	}
	translation := vec3{x: pose[3], y: pose[7], z: pose[11]}
	rotated := transformPoint(inv, translation)
	inv[3] = -rotated.x
	inv[7] = -rotated.y
	inv[11] = -rotated.z
	inv[15] = 1
	return inv, true
}

func transformPoint(matrix [16]float64, point vec3) vec3 {
	x, y, z := point.x, point.y, point.z
	return vec3{
		x: matrix[0]*x + matrix[1]*y + matrix[2]*z + matrix[3],
		y: matrix[4]*x + matrix[5]*y + matrix[6]*z + matrix[7],
		z: matrix[8]*x + matrix[9]*y + matrix[10]*z + matrix[11],
	}
}

func project(k [9]float64, point vec3) (float64, float64) {
	scaleX := k[0] / point.z
	scaleY := k[4] / point.z
	return k[2] + point.x*scaleX, k[5] + point.y*scaleY
}

type renderedDepth struct {
	depth     float32
	sourceID  int
	available bool
}

type renderBuffer struct {
	width  int
	height int
	depths []renderedDepth
}

func newRenderBuffer(width, height int) *renderBuffer {
	return &renderBuffer{width: width, height: height, depths: make([]renderedDepth, width*height)}
}

func (b *renderBuffer) splat(frame DepthFrame, target View) {
	targetToWorld := target.Pose
	worldToTarget, ok := inverseRigidPose(targetToWorld)
	if !ok {
		return
	}
	sourceToWorld := frame.Pose
	sourceToTarget := mat4Mul(worldToTarget, sourceToWorld)
	fx, fy := frame.K[0], frame.K[4]
	cx, cy := frame.K[2], frame.K[5]

	for y := 0; y < frame.Height; y++ {
		for x := 0; x < frame.Width; x++ {
			index := y*frame.Width + x
			z := float64(frame.Depth[index])
			if z <= 0 || math.IsNaN(z) {
				continue
			}
			cameraPoint := vec3{
				x: (float64(x) - cx) * z / fx,
				y: (float64(y) - cy) * z / fy,
				z: z,
			}
			targetPoint := transformPoint(sourceToTarget, cameraPoint)
			if targetPoint.z <= 0 {
				continue
			}
			px, py := project(target.K, targetPoint)
			ix, iy := int(math.Round(px)), int(math.Round(py))
			if ix < 0 || ix >= b.width || iy < 0 || iy >= b.height {
				continue
			}
			outIndex := iy*b.width + ix
			depth := float32(targetPoint.z)
			if !b.depths[outIndex].available || depth < b.depths[outIndex].depth {
				b.depths[outIndex] = renderedDepth{depth: depth, sourceID: frame.ID, available: true}
			}
		}
	}
}
