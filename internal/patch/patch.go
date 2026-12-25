// Package patch patches an AVD system image's ramdisk.img with the release's kernelsu.ko,
// using the release's host ksud (`ksud boot-patch`), and restores it.
package patch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/proc"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/release"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/sdk"
)

const (
	StockSuffix = ".stock"        // our backup of the untouched ramdisk
	StampName   = ".avd-ksu.json" // written next to ramdisk.img after an in-place patch
)

// Target is one supported AVD kernel from avd-targets.json.
type Target struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	APILevel      string `json:"api_level"`
	KMI           string `json:"kmi"`
	BuildID       string `json:"build_id"`
	KernelRelease string `json:"kernel_release"`
}

// Targets is avd-targets.json.
type Targets struct {
	Targets []Target `json:"targets"`
}

// LoadTargets reads the release's avd-targets.json.
func LoadTargets(as *release.Assets) (*Targets, error) {
	p, err := as.Get("avd-targets.json")
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var t Targets
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("avd-targets.json: %w", err)
	}
	return &t, nil
}

// Match returns the target built for this exact kernel release.
func (ts *Targets) Match(rel string) (Target, error) {
	for _, t := range ts.Targets {
		if rel == t.KernelRelease || strings.HasSuffix(rel, "-ab"+t.BuildID) {
			return t, nil
		}
	}
	var known []string
	for _, t := range ts.Targets {
		known = append(known, fmt.Sprintf("%s: %s", t.ID, t.KernelRelease))
	}
	return Target{}, fmt.Errorf("no prebuilt LKM for kernel %s.\nSupported kernels:\n  %s\n"+
		"Update the system image in SDK Manager, or open an issue with this kernel string.",
		rel, strings.Join(known, "\n  "))
}

// Stamp records an in-place patch.
type Stamp struct {
	Variant string `json:"variant"`
	Version string `json:"version"`
	Target  string `json:"target"`
	Kernel  string `json:"kernel"`
}

// RamdiskState describes the image's ramdisk.img for `list` and `status`.
func RamdiskState(img string) string {
	if b, err := os.ReadFile(filepath.Join(img, StampName)); err == nil {
		var s Stamp
		if json.Unmarshal(b, &s) == nil {
			return fmt.Sprintf("patched with %s %s (%s)", s.Variant, s.Version, s.Target)
		}
	}
	if exists(filepath.Join(img, "ramdisk.img"+StockSuffix)) {
		return "has avd-ksu backup but no stamp (unknown state)"
	}
	if exists(filepath.Join(img, "ramdisk.img.backup")) {
		return "probably patched by rootAVD/Magisk (ramdisk.img.backup present)"
	}
	if exists(filepath.Join(img, "ramdisk.img")) {
		return "stock"
	}
	return "missing ramdisk.img"
}

// InPlace reports whether the image's ramdisk.img is replaced by an avd-ksu patch.
func InPlace(img string) bool { return exists(filepath.Join(img, "ramdisk.img"+StockSuffix)) }

// stockSource picks the untouched ramdisk to patch from.
func stockSource(img string, log io.Writer) string {
	if p := filepath.Join(img, "ramdisk.img"+StockSuffix); exists(p) {
		return p
	}
	if p := filepath.Join(img, "ramdisk.img.backup"); exists(p) {
		fmt.Fprintln(log, "note: ramdisk.img.backup found (rootAVD/Magisk); using it as the stock ramdisk")
		return p
	}
	return filepath.Join(img, "ramdisk.img")
}

// HostTriple is the Rust target of the host ksud for this OS.
func HostTriple() (triple, ext string) {
	arch := "x86_64"
	if runtime.GOARCH == "arm64" {
		arch = "aarch64"
	}
	switch runtime.GOOS {
	case "windows":
		return "x86_64-pc-windows-gnu", ".exe"
	case "darwin":
		return arch + "-apple-darwin", ""
	}
	return arch + "-unknown-linux-musl", ""
}

// AndroidKsud is the release's 16 KB aligned on-device ksud.
func AndroidKsud(variant, version string) string {
	return fmt.Sprintf("ksud-%s-%s-x86_64-linux-android", variant, version)
}

// Options for Patch.
type Options struct {
	ImageDir   string
	Assets     *release.Assets
	Out        string // write the patched ramdisk here; "" replaces the SDK ramdisk.img
	AllowShell bool   // root for adb shell (ksud boot-patch --allow-shell)
	Force      bool   // patch even where root is known not to work
	KoPath     string // hidden --ko
	KsudPath   string // hidden --ksud
	Log        io.Writer
}

// Result of Patch.
type Result struct {
	Target  Target
	Kernel  string
	Is16K   bool
	Written string // the patched ramdisk
	InPlace bool
}

// ErrNo16KKsud: a 16 KB image without a 16 KB aligned ksud in the release cannot get root.
var ErrNo16KKsud = errors.New("16 KB image without a 16 KB aligned ksud")

// Patch patches the image's stock ramdisk.
func Patch(o Options) (*Result, error) {
	log := o.Log
	if log == nil {
		log = io.Discard
	}
	as := o.Assets
	rel, err := sdk.KernelRelease(filepath.Join(o.ImageDir, "kernel-ranchu"))
	if err != nil {
		return nil, err
	}
	ts, err := LoadTargets(as)
	if err != nil {
		return nil, err
	}
	t, err := ts.Match(rel)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(log, "kernel %s -> target %s (KMI %s)\n", rel, t.ID, t.KMI)
	res := &Result{Target: t, Kernel: rel, Is16K: sdk.PageSize16K(o.ImageDir)}
	if strings.HasPrefix(as.Variant, "kernelsu-next") && res.Is16K && !as.Has(AndroidKsud(as.Variant, as.Version)) {
		msg := "this is a 16 KB image. The KernelSU-Next manager ships a ksud that is not 16 KB aligned, " +
			"and this release has no 16 KB aligned ksud to replace it, so root will not activate (KernelSU works)."
		if as.Variant == release.SusfsVariant && !o.Force {
			return nil, fmt.Errorf("%w: %s Pass --force to patch it anyway", ErrNo16KKsud, msg)
		}
		fmt.Fprintf(log, "warning: %s Continuing anyway.\n", msg)
	}

	v := as.Version
	ko := o.KoPath
	if ko == "" {
		if ko, err = as.Get(fmt.Sprintf("%s_%s-%s_kernelsu.ko", t.ID, as.Variant, v)); err != nil {
			return nil, err
		}
	}
	triple, ext := HostTriple()
	ksud := o.KsudPath
	if ksud == "" {
		if ksud, err = as.Get(fmt.Sprintf("ksud-%s-%s-%s%s", as.Variant, v, triple, ext)); err != nil {
			return nil, err
		}
	}
	ksuinit, err := as.Get(fmt.Sprintf("ksuinit-x86_64-%s-%s", as.Variant, v))
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(ksud); err == nil {
			os.Chmod(ksud, st.Mode()|0o111)
		}
	}

	src := stockSource(o.ImageDir, log)
	tmp, err := os.MkdirTemp("", "avd-ksu-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	workIn := filepath.Join(tmp, "ramdisk.img")
	if err := copyFile(src, workIn); err != nil {
		return nil, err
	}
	args := []string{"boot-patch", "-b", workIn, "--ramdisk", "--arch", "x86_64",
		"-m", ko, "-i", ksuinit, "--kmi", t.KMI, "-o", tmp, "--out-name", "patched.img"}
	if o.AllowShell {
		args = append(args, "--allow-shell")
	}
	fmt.Fprintf(log, "$ %s %s\n", ksud, strings.Join(args, " "))
	cmd := exec.Command(ksud, args...)
	cmd.Stdout, cmd.Stderr = log, log
	proc.HideWindow(cmd)
	runErr := cmd.Run()
	out := filepath.Join(tmp, "patched.img")
	if runErr != nil || !exists(out) {
		return nil, bootPatchError(runErr)
	}
	if o.Out != "" {
		if err := os.MkdirAll(filepath.Dir(o.Out), 0o755); err != nil {
			return nil, err
		}
		if err := copyFile(out, o.Out); err != nil {
			return nil, err
		}
		res.Written = o.Out
		return res, nil
	}
	backup := filepath.Join(o.ImageDir, "ramdisk.img"+StockSuffix)
	if !exists(backup) {
		if err := copyFile(src, backup); err != nil {
			return nil, err
		}
		fmt.Fprintf(log, "backup: %s\n", backup)
	}
	dst := filepath.Join(o.ImageDir, "ramdisk.img")
	if err := copyFile(out, dst); err != nil {
		return nil, err
	}
	stamp, _ := json.MarshalIndent(Stamp{Variant: as.Variant, Version: v, Target: t.ID, Kernel: rel}, "", "  ")
	if err := os.WriteFile(filepath.Join(o.ImageDir, StampName), stamp, 0o644); err != nil {
		return nil, err
	}
	res.Written, res.InPlace = dst, true
	return res, nil
}

// Restore puts the stock ramdisk back after an in-place patch.
func Restore(img string) error {
	backup := filepath.Join(img, "ramdisk.img"+StockSuffix)
	if !exists(backup) {
		return fmt.Errorf("no %s in %s; nothing to restore", filepath.Base(backup), img)
	}
	if err := copyFile(backup, filepath.Join(img, "ramdisk.img")); err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	os.Remove(filepath.Join(img, StampName))
	return nil
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// copyFile copies src to dst, keeping the modification time like shutil.copy2.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	os.Chtimes(tmp, st.ModTime(), st.ModTime())
	return os.Rename(tmp, dst)
}

// bootPatchError explains a failed `ksud boot-patch`. Only a ksud that ran can have rejected the
// ramdisk; one that did not start (missing, blocked by an antivirus) has another cause.
func bootPatchError(runErr error) error {
	const hint = "a Magisk-patched ramdisk needs its original; see README"
	var exit *exec.ExitError
	switch {
	case runErr == nil:
		return fmt.Errorf("ksud boot-patch wrote no ramdisk (%s)", hint)
	case errors.As(runErr, &exit):
		return fmt.Errorf("ksud boot-patch failed: %w (%s)", runErr, hint)
	default:
		return fmt.Errorf("could not run ksud: %w", runErr)
	}
}
