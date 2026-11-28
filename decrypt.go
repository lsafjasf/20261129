package cenc

import (
	"crypto/aes"
	"crypto/cipher"
	"fmt"
)

// Decrypt parses data, decrypts all protected CENC ranges with keys from keyRing
// and returns a copy of the complete file. Clear and trailing bytes are copied
// unchanged.
func Decrypt(data []byte, keyRing *KeyRing) ([]byte, error) {
	file, err := Parse(data)
	if err != nil {
		return nil, err
	}
	return file.Decrypt(keyRing)
}

// Decrypt decrypts the parsed file. The receiver's Data is never modified.
func (f *File) Decrypt(keyRing *KeyRing) ([]byte, error) {
	out := append([]byte(nil), f.Data...)
	blocks := make(map[KeyID]cipher.Block)
	for _, sample := range f.Samples {
		if !sample.Params.IsProtected {
			continue
		}
		if _, ok := blocks[sample.Params.KID]; ok {
			continue
		}
		key, ok := keyRing.Lookup(sample.Params.KID)
		if !ok {
			return nil, fmt.Errorf("key index %d (kid %s) is not in the local key ring",
				sample.KeyIndex, sample.Params.KID)
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("AES key for kid %s: %w", sample.Params.KID, err)
		}
		blocks[sample.Params.KID] = block
	}
	for _, sample := range f.Samples {
		if !sample.Params.IsProtected {
			continue
		}
		if err := decryptSample(out, sample, blocks[sample.Params.KID]); err != nil {
			return nil, fmt.Errorf("track %d sample %d: %w", sample.TrackID, sample.Number, err)
		}
	}
	return out, nil
}

func decryptSample(data []byte, sample *Sample, block cipher.Block) error {
	switch sample.Params.Scheme {
	case schemeCENC, schemeCENS:
		return decryptCTR(data, sample, block)
	case schemeCBC1, schemeCBCS:
		return decryptCBC(data, sample, block)
	default:
		return fmt.Errorf("unsupported CENC scheme %q", sample.Params.Scheme)
	}
}

func decryptCTR(data []byte, sample *Sample, block cipher.Block) error {
	iv, err := cencCounterIV(sample.IV)
	if err != nil {
		return err
	}
	stream := cipher.NewCTR(block, iv)
	regions, err := protectedRegions(data, sample)
	if err != nil {
		return err
	}
	for _, region := range regions {
		if sample.Params.Scheme == schemeCENS {
			if err := cryptPattern(stream, region, sample.Params.CryptByteBlock, sample.Params.SkipByteBlock); err != nil {
				return err
			}
		} else {
			stream.XORKeyStream(region, region)
		}
	}
	return nil
}

func protectedRegions(data []byte, sample *Sample) ([][]byte, error) {
	var regions [][]byte
	for _, interval := range sample.Intervals {
		if interval.Kind != IntervalProtected {
			continue
		}
		start := interval.FileOffset
		end := start + interval.Length
		if interval.SampleOffset < 0 || interval.Length < 0 ||
			interval.SampleOffset+interval.Length > int64(sample.Size) ||
			start != sample.DataOffset+interval.SampleOffset {
			return nil, fmt.Errorf("protected interval [%d,%d) is outside the sample", start, end)
		}
		if start < 0 || end < start || end > int64(len(data)) {
			return nil, fmt.Errorf("protected interval [%d,%d) is outside sample data", start, end)
		}
		regions = append(regions, data[start:end])
	}
	return regions, nil
}

func cencCounterIV(iv []byte) ([]byte, error) {
	switch len(iv) {
	case 16:
		return append([]byte(nil), iv...), nil
	case 8:
		counter := make([]byte, 16)
		copy(counter, iv)
		return counter, nil
	default:
		return nil, fmt.Errorf("invalid CENC IV size %d", len(iv))
	}
}

func decryptCBC(data []byte, sample *Sample, block cipher.Block) error {
	iv, err := cencCounterIV(sample.IV)
	if err != nil {
		return err
	}
	regions, err := protectedRegions(data, sample)
	if err != nil {
		return err
	}
	if sample.Params.Scheme == schemeCBC1 {
		previous := append([]byte(nil), iv...)
		for _, region := range regions {
			if len(region)%aes.BlockSize != 0 {
				return fmt.Errorf("cbc1 protected range size %d is not a multiple of 16", len(region))
			}
			decryptCBCBlocks(block, region, previous)
		}
		return nil
	}
	if len(sample.Subsamples) == 0 {
		decryptCBCBlocks(block, firstRegion(regions), append([]byte(nil), iv...))
		return nil
	}
	for _, region := range regions {
		previous := append([]byte(nil), iv...)
		if err := decryptCBCPattern(block, region, sample.Params.CryptByteBlock, sample.Params.SkipByteBlock, previous); err != nil {
			return err
		}
	}
	return nil
}

func firstRegion(regions [][]byte) []byte {
	if len(regions) == 0 {
		return nil
	}
	return regions[0]
}

func decryptCBCBlocks(block cipher.Block, data, previous []byte) {
	blocks := len(data) / aes.BlockSize
	var ciphertext [aes.BlockSize]byte
	for i := 0; i < blocks; i++ {
		offset := i * aes.BlockSize
		copy(ciphertext[:], data[offset:offset+aes.BlockSize])
		block.Decrypt(data[offset:offset+aes.BlockSize], data[offset:offset+aes.BlockSize])
		for j := 0; j < aes.BlockSize; j++ {
			data[offset+j] ^= previous[j]
		}
		copy(previous, ciphertext[:])
	}
}

func decryptCBCPattern(block cipher.Block, data []byte, cryptBlocks, skipBlocks uint8, previous []byte) error {
	if cryptBlocks == 0 && skipBlocks == 0 {
		decryptCBCBlocks(block, data, previous)
		return nil
	}
	if cryptBlocks == 0 {
		return fmt.Errorf("invalid zero crypt_byte_block pattern")
	}
	cryptSize := int(cryptBlocks) * aes.BlockSize
	skipSize := int(skipBlocks) * aes.BlockSize
	for off := 0; off < len(data); {
		if len(data)-off < cryptSize {
			break
		}
		decryptCBCBlocks(block, data[off:off+cryptSize], previous)
		off += cryptSize
		if skipSize > len(data)-off {
			off = len(data)
		} else {
			off += skipSize
		}
	}
	return nil
}

func cryptPattern(stream cipher.Stream, data []byte, cryptBlocks, skipBlocks uint8) error {
	if cryptBlocks == 0 && skipBlocks == 0 {
		stream.XORKeyStream(data, data)
		return nil
	}
	if cryptBlocks == 0 {
		return fmt.Errorf("invalid zero crypt_byte_block pattern")
	}
	cryptSize := int(cryptBlocks) * aes.BlockSize
	skipSize := int(skipBlocks) * aes.BlockSize
	for off := 0; off < len(data); {
		if len(data)-off < cryptSize {
			break
		}
		stream.XORKeyStream(data[off:off+cryptSize], data[off:off+cryptSize])
		off += cryptSize
		if skipSize > len(data)-off {
			off = len(data)
		} else {
			off += skipSize
		}
	}
	return nil
}
