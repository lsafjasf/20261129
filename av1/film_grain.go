package av1

import (
	"fmt"

	"av1grain/internal/bitio"
)

func parseFilmGrain(r *bitio.Reader, seq *SequenceHeader, frameType FrameType,
	refIdx [7]uint8, refs *[8]RefFrame) (*FilmGrain, *int, error) {
	if r.Bit() == 0 {
		return nil, nil, r.Err()
	}
	fg := &FilmGrain{
		Apply: true,
		Seed:  uint16(r.Bits(16)),
	}
	fg.Update = frameType != FrameInter || r.Bit() != 0
	if !fg.Update {
		slot := uint8(r.Bits(3))
		found := false
		for _, idx := range refIdx {
			if idx == slot {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, fmt.Errorf("film_grain_params_ref_idx %d is not one of ref_frame_idx", slot)
		}
		ref := refs[slot]
		if !ref.Valid || ref.FilmGrain == nil || !ref.FilmGrain.Apply {
			return nil, nil, fmt.Errorf("film grain slot %d has no grain parameters", slot)
		}
		copied := ref.FilmGrain.clone()
		copied.Update = false
		copied.Seed = fg.Seed
		copied.RefIdx = &slot
		slotCopy := int(slot)
		if err := r.Err(); err != nil {
			return nil, nil, err
		}
		return copied, &slotCopy, nil
	}

	fg.NumYPoints = int(r.Bits(4))
	if fg.NumYPoints > 14 {
		return nil, nil, fmt.Errorf("num_y_points %d exceeds 14", fg.NumYPoints)
	}
	for i := 0; i < fg.NumYPoints; i++ {
		point := ScalingPoint{Value: uint8(r.Bits(8)), Scaling: uint8(r.Bits(8))}
		if i > 0 && fg.YPoints[i-1].Value >= point.Value {
			return nil, nil, fmt.Errorf("point_y_value is not strictly increasing")
		}
		fg.YPoints = append(fg.YPoints, point)
	}
	if !seq.Monochrome {
		fg.ChromaScalingFromLuma = r.Bit() != 0
	}
	if !seq.Monochrome && !fg.ChromaScalingFromLuma &&
		!(seq.SubsamplingX && seq.SubsamplingY && fg.NumYPoints == 0) {
		for plane := 0; plane < 2; plane++ {
			count := int(r.Bits(4))
			if count > 10 {
				return nil, nil, fmt.Errorf("num_uv_points[%d] %d exceeds 10", plane, count)
			}
			fg.NumUVPoints[plane] = count
			for i := 0; i < count; i++ {
				point := ScalingPoint{Value: uint8(r.Bits(8)), Scaling: uint8(r.Bits(8))}
				if i > 0 && fg.UVPoints[plane][i-1].Value >= point.Value {
					return nil, nil, fmt.Errorf("point_uv_value is not strictly increasing")
				}
				fg.UVPoints[plane] = append(fg.UVPoints[plane], point)
			}
		}
	}
	if seq.SubsamplingX && seq.SubsamplingY &&
		(fg.NumUVPoints[0] == 0) != (fg.NumUVPoints[1] == 0) {
		return nil, nil, fmt.Errorf("4:2:0 film grain must have both or neither chroma plane")
	}

	fg.ScalingShift = int(r.Bits(2)) + 8
	fg.ARCoeffLag = int(r.Bits(2))
	numYPos := 2 * fg.ARCoeffLag * (fg.ARCoeffLag + 1)
	if fg.NumYPoints > 0 {
		for i := 0; i < numYPos; i++ {
			fg.ARCoeffsY = append(fg.ARCoeffsY, int16(r.Bits(8))-128)
		}
	}
	for plane := 0; plane < 2; plane++ {
		if fg.NumUVPoints[plane] == 0 && !fg.ChromaScalingFromLuma {
			continue
		}
		numUVPos := numYPos
		if fg.NumYPoints > 0 {
			numUVPos++
		}
		for i := 0; i < numUVPos; i++ {
			fg.ARCoeffsUV[plane] = append(fg.ARCoeffsUV[plane], int16(r.Bits(8))-128)
		}
	}
	fg.ARCoeffShift = int(r.Bits(2)) + 6
	fg.GrainScaleShift = int(r.Bits(2))
	for plane := 0; plane < 2; plane++ {
		if fg.NumUVPoints[plane] == 0 {
			continue
		}
		fg.UVMult[plane] = int16(r.Bits(8)) - 128
		fg.UVLumaMult[plane] = int16(r.Bits(8)) - 128
		fg.UVOffset[plane] = int16(r.Bits(9)) - 256
	}
	fg.Overlap = r.Bit() != 0
	fg.ClipToRestrictedRange = r.Bit() != 0
	return fg, nil, r.Err()
}
