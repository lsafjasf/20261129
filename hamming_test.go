package teletext

import "testing"

func TestHamming84KnownCodewords(t *testing.T) {
	want := [16]byte{
		0x15, 0x02, 0x49, 0x5e, 0x64, 0x73, 0x38, 0x2f,
		0xd0, 0xc7, 0x8c, 0x9b, 0xa1, 0xb6, 0xfd, 0xea,
	}
	for value, expected := range want {
		if got := Hamming84Encode(byte(value)); got != expected {
			t.Fatalf("Hamming84Encode(%d) = 0x%02x, want 0x%02x",
				value, got, expected)
		}
	}
}

func TestHamming84CorrectsSingleError(t *testing.T) {
	for value := byte(0); value < 16; value++ {
		code := Hamming84Encode(value)
		got, corrected, ok := Hamming84Decode(code)
		if !ok || corrected || got != value {
			t.Fatalf("clean decode %d: got=%d corrected=%v ok=%v",
				value, got, corrected, ok)
		}
		for bit := 0; bit < 8; bit++ {
			got, corrected, ok := Hamming84Decode(code ^ 1<<bit)
			if !ok || !corrected || got != value {
				t.Fatalf("value %d bit %d: got=%d corrected=%v ok=%v",
					value, bit, got, corrected, ok)
			}
		}
	}
}

func TestHamming84RejectsDoubleError(t *testing.T) {
	code := Hamming84Encode(0x0a)
	if _, _, ok := Hamming84Decode(code ^ 0x03); ok {
		t.Fatal("double-bit error was accepted")
	}
}

func TestOddParityRoundTrip(t *testing.T) {
	for value := 0; value < 0x80; value++ {
		raw := OddParityEncode(byte(value))
		got, ok := OddParityDecode(raw)
		if !ok || int(got) != value {
			t.Fatalf("parity value %d: got=%d ok=%v", value, got, ok)
		}
	}
	if _, ok := OddParityDecode(OddParityEncode('A') ^ 0x01); ok {
		t.Fatal("parity error was accepted")
	}
}
