package patch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	ts := &Targets{Targets: []Target{
		{ID: "a16-api36.0-6.6", BuildID: "13070261", KernelRelease: "6.6.66-android15-8-gb66429556fb8-ab13070261"},
		{ID: "a15-api35-6.6", BuildID: "12345", KernelRelease: "6.6.57-android15-8-gaaaa-ab12345"},
	}}
	if t1, err := ts.Match("6.6.66-android15-8-gb66429556fb8-ab13070261"); err != nil || t1.ID != "a16-api36.0-6.6" {
		t.Fatalf("exact: %v %v", t1, err)
	}
	// Same build id, local version suffix differs: still that build.
	if t1, err := ts.Match("6.6.57-android15-8-gbbbb-dirty-ab12345"); err != nil || t1.ID != "a15-api35-6.6" {
		t.Fatalf("build id: %v %v", t1, err)
	}
	if _, err := ts.Match("6.6.99-android15-ab1"); err == nil || !strings.Contains(err.Error(), "a15-api35-6.6: ") {
		t.Fatalf("unknown kernel error should list targets: %v", err)
	}
}

func TestRamdiskStateAndRestore(t *testing.T) {
	img := t.TempDir()
	if s := RamdiskState(img); s != "missing ramdisk.img" {
		t.Fatal(s)
	}
	os.WriteFile(filepath.Join(img, "ramdisk.img"), []byte("stock"), 0o644)
	if s := RamdiskState(img); s != "stock" {
		t.Fatal(s)
	}
	if err := Restore(img); err == nil {
		t.Fatal("restore without backup should fail")
	}
	os.WriteFile(filepath.Join(img, "ramdisk.img.backup"), []byte("stock"), 0o644)
	if s := RamdiskState(img); !strings.Contains(s, "rootAVD") {
		t.Fatal(s)
	}
	// What an in-place Patch leaves behind:
	os.WriteFile(filepath.Join(img, "ramdisk.img"+StockSuffix), []byte("stock"), 0o644)
	os.WriteFile(filepath.Join(img, "ramdisk.img"), []byte("patched"), 0o644)
	os.WriteFile(filepath.Join(img, StampName), []byte(`{"variant":"kernelsu","version":"v3.3.1","target":"t1","kernel":"k"}`), 0o644)
	if s := RamdiskState(img); s != "patched with kernelsu v3.3.1 (t1)" {
		t.Fatal(s)
	}
	if !InPlace(img) {
		t.Fatal("InPlace should be true")
	}
	if src := stockSource(img, os.Stderr); filepath.Base(src) != "ramdisk.img"+StockSuffix {
		t.Fatalf("stock source %s", src)
	}
	if err := Restore(img); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(img, "ramdisk.img"))
	if string(b) != "stock" || InPlace(img) {
		t.Fatalf("after restore: %q inplace=%v", b, InPlace(img))
	}
	if _, err := os.Stat(filepath.Join(img, StampName)); err == nil {
		t.Fatal("stamp should be removed")
	}
}

func TestBootPatchError(t *testing.T) {
	notStarted := exec.Command(filepath.Join(t.TempDir(), "no-such-ksud")).Run()
	if err := bootPatchError(notStarted); !errors.Is(err, notStarted) || strings.Contains(err.Error(), "Magisk") {
		t.Fatalf("ksud did not start: %v", err)
	}
	exited := &exec.ExitError{ProcessState: &os.ProcessState{}}
	if err := bootPatchError(exited); !errors.Is(err, exited) || !strings.Contains(err.Error(), "Magisk") {
		t.Fatalf("ksud failed: %v", err)
	}
	if err := bootPatchError(nil); err == nil {
		t.Fatal("no output file must be an error")
	}
}
