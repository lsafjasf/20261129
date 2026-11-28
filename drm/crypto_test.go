package drm

import (
	"bytes"
	"testing"
)

func TestAESCTRRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 16)
	iv := bytes.Repeat([]byte{0x07}, 16)
	plaintext := []byte("live fragment payload: epoch rotation in ctr mode")

	ciphertext, err := AESCTR(key, iv, plaintext)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(ciphertext, plaintext) {
		t.Fatal("ciphertext equals plaintext")
	}
	got, err := AESCTR(key, iv, ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("round trip mismatch: %q", got)
	}
}

func TestAESCTRRejectsBadIV(t *testing.T) {
	if _, err := AESCTR(make([]byte, 16), []byte("short"), []byte{1}); err == nil {
		t.Fatal("expected error for short iv")
	}
}
