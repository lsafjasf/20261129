package seq

import "testing"

func TestDiff(t *testing.T) {
	cases := []struct {
		name        string
		value, base uint16
		want        int
	}{
		{"forward", 105, 100, 5},
		{"behind", 100, 105, -5},
		{"wrap forward", 3, 65533, 6},
		{"wrap behind", 65533, 3, -6},
		{"half space", 32768, 0, 32768},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Diff(tc.value, tc.base); got != tc.want {
				t.Fatalf("Diff(%d,%d) = %d, want %d", tc.value, tc.base, got, tc.want)
			}
		})
	}
}

func TestAddAndAhead(t *testing.T) {
	if got := Add(65534, 5); got != 3 {
		t.Fatalf("Add wrap = %d, want 3", got)
	}
	if !Ahead(3, 65533) {
		t.Fatal("3 should be ahead of 65533 across wrap")
	}
	if Ahead(65533, 3) {
		t.Fatal("65533 should be behind 3 across wrap")
	}
}
