// Package ksu does the on-device steps after patching: the 16 KB aligned ksud and the SUSFS
// module.
package ksu

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/device"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/patch"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/release"
)

const (
	// SusfsModuleID is the module id of susfs-module/.
	SusfsModuleID = "susfs_guard_lkm_avd"
	// legacy (pre-module-zip) install paths, still removed by RemoveSusfs
	susfsKo     = "/data/adb/susfs_guard_lkm.ko"
	susfsScript = "/data/adb/post-fs-data.d/50-susfs-guard.sh"
)

// SusfsZip is the release's module zip name.
func SusfsZip(version string) string {
	return fmt.Sprintf("%s-x86_64-%s.zip", SusfsModuleID, version)
}

// ErrNoShellRoot: the step needs root for adb shell (a ramdisk patched with --allow-shell).
var ErrNoShellRoot = errors.New("adb shell did not get root")

// InstallKsud installs the release's 16 KB aligned on-device ksud as /data/adb/ksud. For
// KernelSU-Next on 16 KB images, whose manager's libksud.so cannot run there: without
// /data/adb/ksud there is no `su`, no boot stages, and the manager itself has no root. adb shell
// must be allowed root, so the ramdisk needs --allow-shell for this step: this ksud asks the
// kernel for root (`ksud debug su`) and copies itself into place (`ksud install`).
func InstallKsud(adb *device.ADB, as *release.Assets, log io.Writer) error {
	name := patch.AndroidKsud(as.Variant, as.Version)
	if !as.Has(name) {
		return fmt.Errorf("%s %s has no 16 KB aligned ksud (%s); use a newer release", as.Variant, as.Version, name)
	}
	src, err := as.Get(name)
	if err != nil {
		return err
	}
	const tmp = "/data/local/tmp/avd-ksu"
	if _, err := adb.Shell("rm -rf " + tmp + " && mkdir -p " + tmp); err != nil {
		return err
	}
	if _, err := adb.Try("push", src, tmp+"/ksud"); err != nil {
		return err
	}
	// `ksud debug su` gets root through the kernel's GRANT_ROOT call (allowed for the shell when it
	// is in the allowlist or allow_shell is set) and runs a root shell that reads the commands from
	// stdin. Its `su` mode would not work: that expects the kernel to have escalated the exec of
	// /system/bin/su already, which needs /data/adb/ksud to exist.
	out, err := adb.Shell("chmod 755 " + tmp + "/ksud && echo '" + tmp + "/ksud install && /data/adb/ksud --version' | " +
		tmp + "/ksud debug su 2>&1; rc=$?; rm -rf " + tmp + "; echo rc=$rc")
	if err != nil {
		return err
	}
	out = strings.TrimSpace(out)
	fmt.Fprintln(log, out)
	if !strings.HasSuffix(out, "rc=0") {
		return fmt.Errorf("%w: patch the ramdisk with --allow-shell, start the emulator with it, and run "+
			"this again (until ksud is installed, the manager cannot grant root to Shell)", ErrNoShellRoot)
	}
	return nil
}

// PushSusfs copies the release's module zip to the AVD's Download folder, to be installed from
// the manager (no root needed). It returns the path on the device.
func PushSusfs(adb *device.ADB, as *release.Assets) (string, error) {
	zname := SusfsZip(as.Version)
	if !as.Has(zname) {
		return "", fmt.Errorf("%s %s has no %s; use a newer release", release.SusfsVariant, as.Version, zname)
	}
	if ps, err := adb.PageSize(); err == nil && ps == 16384 {
		// The manager installs and lists modules with its own libksud.so, which is 4 KB aligned:
		// on 16 KB images "Module > Install" fails (error 139) and the module list stays empty.
		return "", fmt.Errorf("this is a 16 KB image: the KernelSU-Next manager cannot install or list modules " +
			"here. Boot the ramdisk patched with --allow-shell and install it with root for adb shell instead")
	}
	src, err := as.Get(zname)
	if err != nil {
		return "", err
	}
	dest := "/sdcard/Download/" + zname
	if err := adb.PushRetry(src, dest, 10); err != nil {
		return "", err
	}
	return dest, nil
}

var (
	devBuild = regexp.MustCompile(`-\d+-g[0-9a-f]+`)
	shaBuild = regexp.MustCompile(`^(?:ksud )?[0-9a-f]{7,40}(?:\s|$)`)
)

// IsDevKsud reports whether a `ksud --version` output is a dev build ("3.4.2-100-ga6c81fa4", or
// only a commit when built from a checkout without tags) rather than a release ("3.4.2").
func IsDevKsud(ver string) bool { return devBuild.MatchString(ver) || shaBuild.MatchString(ver) }

// checkSusfsAVD makes sure adb shell has root and the AVD runs the preview's ksud.
func checkSusfsAVD(adb *device.ADB, force bool) error {
	if !adb.HasShellRoot() {
		return fmt.Errorf("%w: `su` did not give root; finish the manager setup of the patched AVD and boot a "+
			"ramdisk patched with --allow-shell", ErrNoShellRoot)
	}
	if force {
		return nil
	}
	// The preview's manager installs a ksud built from a dev commit; a release ksud ("3.4.2",
	// "3.3.1") means the AVD runs a regular kernelsu.ko, which this module was not built against.
	ver, err := adb.Shell("su -c '/data/adb/ksud --version'")
	if err != nil {
		return err
	}
	if ver = strings.TrimSpace(ver); !IsDevKsud(ver) {
		return fmt.Errorf("/data/adb/ksud reports %q: this AVD looks rooted with a regular release. Patch it "+
			"with --variant %s and install that release's manager, or pass --force", ver, release.SusfsVariant)
	}
	return nil
}

// InstallSusfs installs the release's module zip with `ksud module install` and loads it now
// (needs root for adb shell).
func InstallSusfs(adb *device.ADB, as *release.Assets, force bool, log io.Writer) error {
	if err := checkSusfsAVD(adb, force); err != nil {
		return err
	}
	zname := SusfsZip(as.Version)
	if !as.Has(zname) {
		return fmt.Errorf("%s %s has no %s; use a newer release", release.SusfsVariant, as.Version, zname)
	}
	src, err := as.Get(zname)
	if err != nil {
		return err
	}
	if _, err := adb.Try("push", src, "/data/local/tmp/susfs-module.zip"); err != nil {
		return err
	}
	staged := "/data/adb/modules_update/" + SusfsModuleID
	out, err := adb.Root(`/data/adb/ksud module install /data/local/tmp/susfs-module.zip
rc=$?
rm -f /data/local/tmp/susfs-module.zip
[ "$rc" = 0 ] || { echo "module install failed: rc=$rc"; exit 1; }
# Load the staged copy now instead of waiting for a restart (no-op when SUSFS is already up).
if [ -d /sys/module/susfs_guard_lkm ]; then
  echo "SUSFS already loaded: $(/data/adb/ksud susfs version); the module takes over at the next restart"
else
  /system/bin/sh ` + staged + `/load.sh now
  tail -n 3 ` + staged + `/load.log
  if [ -d /sys/module/susfs_guard_lkm ]; then echo "SUSFS loaded: $(/data/adb/ksud susfs version)"
  else echo "SUSFS NOT loaded"; fi
fi
`)
	fmt.Fprintln(log, strings.TrimSpace(out))
	if err != nil {
		return err
	}
	if strings.Contains(out, "module install failed") || strings.Contains(out, "SUSFS NOT loaded") {
		return errors.New("SUSFS module install or load failed (see above)")
	}
	return nil
}

// RemoveSusfs uninstalls the module (and a legacy install) and unloads SUSFS.
func RemoveSusfs(adb *device.ADB, log io.Writer) error {
	if err := checkSusfsAVD(adb, true); err != nil {
		return err
	}
	out, err := adb.Root(`rm -f ` + susfsScript + ` ` + susfsKo + `
if [ -d /data/adb/modules/` + SusfsModuleID + ` ] || [ -d /data/adb/modules_update/` + SusfsModuleID + ` ]; then
  /data/adb/ksud module uninstall ` + SusfsModuleID + `
fi
[ -d /sys/module/susfs_guard_lkm ] && /data/adb/ksud susfs unload
echo "removed (the module directory goes away at the next restart)"
`)
	fmt.Fprintln(log, strings.TrimSpace(out))
	return err
}

// SusfsStatus returns the module's description line (the ✅/❌ card text), with root.
func SusfsStatus(adb *device.ADB) (string, error) {
	out, err := adb.Shell("su -c 'grep -h ^description= /data/adb/modules/" + SusfsModuleID + "/module.prop'")
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "description="), nil
}
