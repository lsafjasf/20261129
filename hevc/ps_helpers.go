package hevc

import (
	"errors"
	"fmt"
)

func readBool(r *BitReader) (bool, error) {
	v, err := r.Bit()
	return v != 0, err
}

func readBools(r *BitReader, dst ...*bool) error {
	for _, p := range dst {
		v, err := readBool(r)
		if err != nil {
			return err
		}
		*p = v
	}
	return nil
}

func readU8(r *BitReader, n int) (uint8, error) {
	v, err := r.Bits(n)
	return uint8(v), err
}

func readU8UE(r *BitReader) (uint8, error) {
	v, err := r.UE()
	if err != nil {
		return 0, err
	}
	if v > 255 {
		return 0, fmt.Errorf("Exp-Golomb value %d does not fit uint8", v)
	}
	return uint8(v), nil
}

func divCeil(a, b uint32) uint32 {
	return (a + b - 1) / b
}

func chromaSubsampling(idc uint32) (uint32, uint32, error) {
	switch idc {
	case 0:
		return 1, 1, nil
	case 1:
		return 2, 2, nil
	case 2:
		return 2, 1, nil
	case 3:
		return 1, 1, nil
	default:
		return 0, 0, fmt.Errorf("invalid chroma_format_idc %d", idc)
	}
}

func parseProfileTierLevel(r *BitReader, profilePresent bool, maxSubLayersMinus1 uint8, sps *SPS) error {
	if profilePresent {
		if err := r.Skip(2); err != nil {
			return err
		}
		tier, err := readBool(r)
		if err != nil {
			return err
		}
		if err = r.Skip(5 + 32 + 4); err != nil {
			return err
		}
		if _, err := r.Bits(44); err != nil {
			return err
		}
		if sps != nil {
			sps.GeneralTierFlag = tier
		}
	}
	level, err := r.Bits(8)
	if err != nil {
		return err
	}
	if sps != nil {
		sps.GeneralLevelIDC = uint8(level)
	}
	var profileFlags [8]bool
	var levelFlags [8]bool
	for i := uint8(0); i < maxSubLayersMinus1; i++ {
		if profileFlags[i], err = readBool(r); err != nil {
			return err
		}
		if levelFlags[i], err = readBool(r); err != nil {
			return err
		}
	}
	if maxSubLayersMinus1 > 0 {
		for i := uint8(maxSubLayersMinus1); i < 8; i++ {
			if err = r.Skip(2); err != nil {
				return err
			}
		}
	}
	for i := uint8(0); i < maxSubLayersMinus1; i++ {
		if profileFlags[i] {
			if err = r.Skip(2 + 1 + 5 + 32 + 4 + 44); err != nil {
				return err
			}
		}
		if levelFlags[i] {
			if err = r.Skip(8); err != nil {
				return err
			}
		}
	}
	return nil
}

func skipScalingList(r *BitReader) error {
	for sizeID := 0; sizeID < 4; sizeID++ {
		step := 1
		if sizeID == 3 {
			step = 3
		}
		for matrixID := 0; matrixID < 6; matrixID += step {
			pred, err := readBool(r)
			if err != nil {
				return err
			}
			if !pred {
				if _, err = r.UE(); err != nil {
					return err
				}
				continue
			}
			coefNum := 1 << uint(4+sizeID*2)
			if coefNum > 64 {
				coefNum = 64
			}
			if sizeID > 1 {
				if _, err = r.SE(); err != nil {
					return err
				}
			}
			for i := 0; i < coefNum; i++ {
				if _, err = r.SE(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func parseShortTermRPS(r *BitReader, idx, numSets uint32, prior []ShortTermRPS, inSlice bool) (ShortTermRPS, error) {
	var out ShortTermRPS
	predicted := false
	var err error
	if idx != 0 {
		predicted, err = readBool(r)
		if err != nil {
			return out, err
		}
	}
	if predicted {
		deltaIdx := uint32(1)
		if inSlice {
			if deltaIdx, err = r.UE(); err != nil {
				return out, err
			}
			deltaIdx++
		}
		if _, err = readBool(r); err != nil {
			return out, err
		}
		if _, err = r.UE(); err != nil {
			return out, err
		}
		if deltaIdx > idx {
			return out, errors.New("short-term RPS prediction delta is out of range")
		}
		refIdx := idx - deltaIdx
		if int(refIdx) >= len(prior) {
			return out, errors.New("short-term RPS prediction references missing RPS")
		}
		ref := prior[refIdx]
		count := uint32(0)
		usedCount := uint32(0)
		for j := uint32(0); j <= ref.NumDeltaPocs; j++ {
			used, e := readBool(r)
			if e != nil {
				return out, e
			}
			if used {
				usedCount++
			}
			if !used {
				useDelta, e := readBool(r)
				if e != nil {
					return out, e
				}
				if useDelta {
					usedCount++
				}
			}
			count++
		}
		out.NumDeltaPocs = count
		out.NumNegativePics = count
		out.UsedCount = usedCount
		return out, nil
	}
	if out.NumNegativePics, err = r.UE(); err != nil {
		return out, err
	}
	if out.NumPositivePics, err = r.UE(); err != nil {
		return out, err
	}
	if out.NumNegativePics+out.NumPositivePics > 32 {
		return out, fmt.Errorf("unreasonable RPS size %d", out.NumNegativePics+out.NumPositivePics)
	}
	out.UsedNegative = make([]bool, out.NumNegativePics)
	for i := uint32(0); i < out.NumNegativePics; i++ {
		if _, err = r.UE(); err != nil {
			return out, err
		}
		if out.UsedNegative[i], err = readBool(r); err != nil {
			return out, err
		}
		if out.UsedNegative[i] {
			out.UsedCount++
		}
	}
	out.UsedPositive = make([]bool, out.NumPositivePics)
	for i := uint32(0); i < out.NumPositivePics; i++ {
		if _, err = r.UE(); err != nil {
			return out, err
		}
		if out.UsedPositive[i], err = readBool(r); err != nil {
			return out, err
		}
		if out.UsedPositive[i] {
			out.UsedCount++
		}
	}
	out.NumDeltaPocs = out.NumNegativePics + out.NumPositivePics
	return out, nil
}
