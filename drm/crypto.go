package drm

import (
	"crypto/aes"
	"crypto/cipher"
	"fmt"
)

// AESCTR applies AES-CTR in place: it decrypts ciphertext when given
// ciphertext and encrypts plaintext when given plaintext, because CTR is a
// symmetric keystream XOR. The key must be 16, 24 or 32 bytes and iv must be
// the block-size counter carried by the sample (16 bytes for CENC).
//
// This helper performs no authorization itself. Callers must first pass
// Session.SubmitSample; decrypting without gate approval would bypass the
// epoch and license checks.
func AESCTR(key, iv, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("drm: invalid content key: %w", err)
	}
	if len(iv) != aes.BlockSize {
		return nil, fmt.Errorf("drm: ctr iv length %d, want %d", len(iv), aes.BlockSize)
	}
	out := make([]byte, len(data))
	stream := cipher.NewCTR(block, iv)
	stream.XORKeyStream(out, data)
	return out, nil
}
