package sdk

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeBzImage writes a minimal bzImage header whose version string is ver.
func writeBzImage(t *testing.T, path, ver string) {
	t.Helper()
	d := make([]byte, 0x1000)
	copy(d[0x202:], "HdrS")
	const off = 0x400
	binary.LittleEndian.PutUint16(d[0x20E:], off-0x200)
	copy(d[off:], ver+"\x00")
	if err := os.WriteFile(path, d, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestKernelRelease(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "kernel-ranchu")
	writeBzImage(t, p, "6.6.66-android15-8-gb66429556fb8-ab13070261 (build@host) #1 SMP")
	rel, err := KernelRelease(p)
	if err != nil {
		t.Fatal(err)
	}
	if rel != "6.6.66-android15-8-gb66429556fb8-ab13070261" {
		t.Fatalf("got %q", rel)
	}
	arm := filepath.Join(dir, "Image")
	os.WriteFile(arm, make([]byte, 0x1000), 0o644)
	if _, err := KernelRelease(arm); err == nil || !strings.Contains(err.Error(), "arm64") {
		t.Fatalf("want arm64 error, got %v", err)
	}
}

func TestReadINI(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.ini")
	os.WriteFile(p, []byte("abi.type = x86_64\r\nimage.sysdir.1=system-images\\android-35\\google_apis_playstore\\x86_64\\\nnoise\nk=a=b\n"), 0o644)
	m, err := ReadINI(p)
	if err != nil {
		t.Fatal(err)
	}
	if m["abi.type"] != "x86_64" || m["k"] != "a=b" || !strings.HasPrefix(m["image.sysdir.1"], "system-images\\") {
		t.Fatalf("got %v", m)
	}
}

func TestListAVDsAndImageDir(t *testing.T) {
	root := t.TempDir()
	sdkDir := filepath.Join(root, "sdk")
	img := filepath.Join(sdkDir, "system-images", "android-35", "google_apis_playstore", "x86_64")
	os.MkdirAll(img, 0o755)
	writeBzImage(t, filepath.Join(img, "kernel-ranchu"), "6.6.57 x")
	home := filepath.Join(root, "avd")
	for _, n := range []string{"b-avd", "A-avd"} {
		os.MkdirAll(filepath.Join(home, n+".avd"), 0o755)
		os.WriteFile(filepath.Join(home, n+".ini"), []byte("path=/does/not/exist\n"), 0o644)
		os.WriteFile(filepath.Join(home, n+".avd", "config.ini"),
			[]byte("image.sysdir.1=system-images\\android-35\\google_apis_playstore\\x86_64\\\n"), 0o644)
	}
	os.WriteFile(filepath.Join(home, "orphan.ini"), []byte("path=/nope\n"), 0o644)
	t.Setenv("ANDROID_AVD_HOME", home)
	t.Setenv("ANDROID_SDK_ROOT", sdkDir)
	avds, err := ListAVDs()
	if err != nil {
		t.Fatal(err)
	}
	if len(avds) != 2 || avds[0].Name != "A-avd" || avds[1].Name != "b-avd" {
		t.Fatalf("got %+v", avds)
	}
	got, err := avds[0].ImageDir()
	if err != nil || got != img {
		t.Fatalf("ImageDir = %q, %v", got, err)
	}
	if _, err := FindAVD("nope"); err == nil || !strings.Contains(err.Error(), "A-avd, b-avd") {
		t.Fatalf("FindAVD error = %v", err)
	}
}

func TestPageSize16K(t *testing.T) {
	dir := t.TempDir()
	if PageSize16K(dir) {
		t.Fatal("no cmdline file should mean 4 KB")
	}
	os.WriteFile(filepath.Join(dir, "kernel_cmdline.txt"), []byte("console=ttyS0 page_shift=14\n"), 0o644)
	if !PageSize16K(dir) {
		t.Fatal("page_shift=14 should mean 16 KB")
	}
}
