package cenc

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"
)

func TestDecryptCENCSchemes(t *testing.T) {
	tests := []struct {
		name   string
		scheme string
		ivSize int
		crypt  uint8
		skip   uint8
	}{
		{name: "cenc-16", scheme: schemeCENC, ivSize: 16},
		{name: "cenc-8", scheme: schemeCENC, ivSize: 8},
		{name: "cens-pattern", scheme: schemeCENS, ivSize: 16, crypt: 1, skip: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testSchemeRoundTrip(t, tc.scheme, tc.ivSize, tc.crypt, tc.skip)
		})
	}
}

func TestDecryptCBCSchemes(t *testing.T) {
	tests := []struct {
		name   string
		scheme string
		crypt  uint8
		skip   uint8
	}{
		{name: "cbc1", scheme: schemeCBC1},
		{name: "cbcs-pattern", scheme: schemeCBCS, crypt: 1, skip: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testSchemeRoundTrip(t, tc.scheme, 16, tc.crypt, tc.skip)
		})
	}
}

func testSchemeRoundTrip(t *testing.T, scheme string, ivSize int, crypt, skip uint8) {
	t.Helper()
	key := randomBytes(t, 16)
	kidBytes := randomBytes(t, 16)
	iv := randomBytes(t, ivSize)
	plain := randomBytes(t, 128)
	subsamples := []Subsample{
		{ClearBytes: 7, ProtectedBytes: 48},
		{ClearBytes: 9, ProtectedBytes: 64},
	}
	var kid KeyID
	copy(kid[:], kidBytes)
	params := EncryptionParams{
		Scheme: scheme, IsProtected: true, IVSize: uint8(ivSize), KID: kid,
		CryptByteBlock: crypt, SkipByteBlock: skip,
	}
	prefix := randomBytes(t, 13)
	data := append(append([]byte(nil), prefix...), plain...)
	file := &File{Data: data}
	sample := &Sample{
		TrackID: 1, Number: 1, DataOffset: int64(len(prefix)),
		Size: uint32(len(plain)), IV: iv, Params: params, Subsamples: subsamples,
	}
	if err := buildIntervals(file, sample); err != nil {
		t.Fatal(err)
	}
	plaintext := append([]byte(nil), data...)
	encryptSampleRanges(t, data, sample, key)
	file.Samples = []*Sample{sample}
	keyRing, err := NewKeyRing(Key{KID: kid, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	output, err := file.Decrypt(keyRing)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if !bytes.Equal(output, plaintext) {
		t.Fatal("decrypted output does not match original plaintext")
	}
}

func encryptSampleRanges(t *testing.T, data []byte, sample *Sample, key []byte) {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	iv := append([]byte(nil), sample.IV...)
	if len(iv) == 8 {
		iv = append(iv, make([]byte, 8)...)
	}
	switch sample.Params.Scheme {
	case schemeCENC, schemeCENS:
		stream := cipher.NewCTR(block, iv)
		for _, interval := range sample.Intervals {
			if interval.Kind != IntervalProtected {
				continue
			}
			region := data[interval.FileOffset : interval.FileOffset+interval.Length]
			if sample.Params.Scheme == schemeCENS {
				encryptPatternCTR(t, stream, region, sample.Params.CryptByteBlock, sample.Params.SkipByteBlock)
			} else {
				stream.XORKeyStream(region, region)
			}
		}
	case schemeCBC1:
		previous := append([]byte(nil), iv...)
		for _, interval := range sample.Intervals {
			if interval.Kind == IntervalProtected {
				region := data[interval.FileOffset : interval.FileOffset+interval.Length]
				encryptCBCBlocks(t, block, region, previous)
			}
		}
	case schemeCBCS:
		for _, interval := range sample.Intervals {
			if interval.Kind != IntervalProtected {
				continue
			}
			previous := append([]byte(nil), iv...)
			region := data[interval.FileOffset : interval.FileOffset+interval.Length]
			encryptPatternCBC(t, block, region, sample.Params.CryptByteBlock, sample.Params.SkipByteBlock, previous)
		}
	}
}

func encryptPatternCTR(t *testing.T, stream cipher.Stream, data []byte, cryptBlocks, skipBlocks uint8) {
	t.Helper()
	if cryptBlocks == 0 {
		stream.XORKeyStream(data, data)
		return
	}
	cryptSize := int(cryptBlocks) * aes.BlockSize
	skipSize := int(skipBlocks) * aes.BlockSize
	for off := 0; off < len(data); {
		if len(data)-off < cryptSize {
			return
		}
		stream.XORKeyStream(data[off:off+cryptSize], data[off:off+cryptSize])
		off += cryptSize
		if skipSize > len(data)-off {
			return
		}
		off += skipSize
	}
}

func encryptCBCBlocks(t *testing.T, block cipher.Block, data, previous []byte) {
	t.Helper()
	var input, output [aes.BlockSize]byte
	for off := 0; off+aes.BlockSize <= len(data); off += aes.BlockSize {
		for i := 0; i < aes.BlockSize; i++ {
			input[i] = data[off+i] ^ previous[i]
		}
		block.Encrypt(output[:], input[:])
		copy(data[off:off+aes.BlockSize], output[:])
		copy(previous, output[:])
	}
}

func encryptPatternCBC(t *testing.T, block cipher.Block, data []byte, cryptBlocks, skipBlocks uint8, previous []byte) {
	t.Helper()
	if cryptBlocks == 0 {
		encryptCBCBlocks(t, block, data, previous)
		return
	}
	cryptSize := int(cryptBlocks) * aes.BlockSize
	skipSize := int(skipBlocks) * aes.BlockSize
	for off := 0; off < len(data); {
		if len(data)-off < cryptSize {
			return
		}
		encryptCBCBlocks(t, block, data[off:off+cryptSize], previous)
		off += cryptSize
		if skipSize > len(data)-off {
			return
		}
		off += skipSize
	}
}
