package ksu

import "testing"

func TestIsDevKsud(t *testing.T) {
	for ver, want := range map[string]bool{
		"ksud 3.4.2-100-ga6c81fa4": true,
		"3.4.2-100-ga6c81fa4":      true,
		"ksud 2eed7e95":            true, // built from a checkout without tags
		"2eed7e95\n":               true,
		"ksud 3.4.2":               false,
		"3.3.1":                    false,
	} {
		if got := IsDevKsud(ver); got != want {
			t.Errorf("IsDevKsud(%q) = %v, want %v", ver, got, want)
		}
	}
	if SusfsZip("v3.4.2-111-g4d58e755") != "susfs_guard_lkm_avd-x86_64-v3.4.2-111-g4d58e755.zip" {
		t.Error(SusfsZip("v3.4.2-111-g4d58e755"))
	}
}
