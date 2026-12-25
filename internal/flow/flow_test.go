package flow

import "testing"

func TestNeedsShell(t *testing.T) {
	for _, c := range []struct {
		variant string
		is16K   bool
		want    bool
	}{
		{"kernelsu", false, false}, {"kernelsu", true, false},
		{"kernelsu-next", false, false}, {"kernelsu-next", true, true},
		{"kernelsu-next-susfs", false, true}, {"kernelsu-next-susfs", true, true},
	} {
		if got := NeedsShell(c.variant, c.is16K); got != c.want {
			t.Errorf("NeedsShell(%s, %v) = %v", c.variant, c.is16K, got)
		}
	}
}
