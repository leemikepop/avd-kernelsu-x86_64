package main

import (
	"testing"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/release"
)

func TestShortVariants(t *testing.T) {
	for in, want := range map[string]string{
		"ksu": "kernelsu", "ksun": "kernelsu-next", "ksun-susfs": "kernelsu-next-susfs", "ksun-sus": "kernelsu-next-susfs",
		"kernelsu": "kernelsu", "kernelsu-next": "kernelsu-next", "kernelsu-next-susfs": "kernelsu-next-susfs",
	} {
		v := in
		if err := validVariant(&v, release.Variants); err != nil || v != want {
			t.Errorf("%s: got %s, %v; want %s", in, v, err, want)
		}
	}
	for _, in := range []string{"ksu", "magisk", ""} { // `avd-ksu ksud` has no plain KernelSU
		v := in
		if validVariant(&v, []string{"kernelsu-next", release.SusfsVariant}) == nil {
			t.Errorf("%q was accepted", in)
		}
	}
}
