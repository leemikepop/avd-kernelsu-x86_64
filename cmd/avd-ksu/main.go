// avd-ksu roots a stock Android Studio AVD (x86_64) with the KernelSU / KernelSU-Next LKM.
//
// Only the system image's ramdisk.img is patched; the kernel stays stock. The kernelsu.ko for
// each AVD kernel is built in CI against that kernel's exact source and published in this
// repository's GitHub Releases, together with host ksud binaries.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/device"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/ksu"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/patch"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/release"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/sdk"
)

// version (v1.0.0) and commit are set at build time (-ldflags "-X main.version=... -X main.commit=...").
var version, commit = "dev", ""

const usage = `avd-ksu %s: root a stock Android Studio AVD (x86_64) with KernelSU / KernelSU-Next LKM.

Without arguments it opens the graphical interface in your browser.

  avd-ksu setup   --avd <name> [--variant V] [--version V] [--allow-shell] [--in-place] [--wipe]   (patch, boot, install the manager, restart)
  avd-ksu start   --avd <name>   (boot an AVD set up by avd-ksu with its patched ramdisk)
  avd-ksu list
  avd-ksu patch   --avd <name> [--variant ksu|ksun|ksun-susfs] [--version V] [--out FILE] [--allow-shell]
  avd-ksu restore --avd <name>
  avd-ksu status  --avd <name>
  avd-ksu susfs   [--serial emulator-5554] [--version V] [--push | --remove]   (kernelsu-next-susfs only)
  avd-ksu ksud    [--serial emulator-5554] [--variant ksun|ksun-susfs] [--version V]   (16 KB images)
  avd-ksu version

Run "avd-ksu <command> -h" for the options of a command.
`

var stdout io.Writer = os.Stdout

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return runGUI(nil)
	}
	cmds := map[string]func([]string) error{
		"list": cmdList, "status": cmdStatus, "patch": cmdPatch, "restore": cmdRestore,
		"ksud": cmdKsud, "susfs": cmdSusfs, "gui": runGUI, "setup": cmdSetup, "start": cmdStart,
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprintf(stdout, usage, version)
		return nil
	case "version", "--version":
		fmt.Fprintln(stdout, strings.TrimSpace(version+" "+commit))
		return nil
	}
	f, ok := cmds[args[0]]
	if !ok {
		fmt.Fprintf(os.Stderr, usage, version)
		return fmt.Errorf("unknown command %q", args[0])
	}
	return f(args[1:])
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

// parse also allows flags after positional arguments, which flag stops at.
func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return nil
}

// imageFlags are --avd and the hidden --image-dir.
type imageFlags struct{ avd, imageDir string }

func (f *imageFlags) add(fs *flag.FlagSet) {
	fs.StringVar(&f.avd, "avd", "", "AVD name (see `list`)")
	fs.StringVar(&f.imageDir, "image-dir", "", "system image dir instead of --avd")
}

func (f *imageFlags) resolve() (string, error) {
	if f.imageDir != "" {
		return f.imageDir, nil
	}
	if f.avd == "" {
		return "", errors.New("pass --avd <name> (see `list`) or --image-dir")
	}
	a, err := sdk.FindAVD(f.avd)
	if err != nil {
		return "", err
	}
	return a.ImageDir()
}

// variantNames are the short names --variant takes besides the full ones; ksun-sus is the one in the
// release's file names.
var variantNames = map[string]string{"ksu": "kernelsu", "ksun": "kernelsu-next",
	"ksun-susfs": release.SusfsVariant, "ksun-sus": release.SusfsVariant}

// validVariant replaces a short variant name with the full one and checks it.
func validVariant(v *string, allowed []string) error {
	if full, ok := variantNames[*v]; ok {
		*v = full
	}
	for _, a := range allowed {
		if *v == a {
			return nil
		}
	}
	var names []string
	for _, n := range []string{"ksu", "ksun", "ksun-susfs"} {
		if slices.Contains(allowed, variantNames[n]) {
			names = append(names, n)
		}
	}
	return fmt.Errorf("--variant must be one of %s (or %s)", strings.Join(names, ", "), strings.Join(allowed, ", "))
}

func cmdList(args []string) error {
	fs := newFlags("list")
	if err := parse(fs, args); err != nil {
		return err
	}
	avds, err := sdk.ListAVDs()
	if err != nil {
		return err
	}
	if len(avds) == 0 {
		fmt.Fprintf(stdout, "no AVDs in %s\n", sdk.AVDHome())
	}
	for _, a := range avds {
		img, err := a.ImageDir()
		if err == nil {
			var rel string
			if rel, err = sdk.KernelRelease(filepath.Join(img, "kernel-ranchu")); err == nil {
				abi := a.Config["abi.type"]
				if abi == "" {
					abi = "?"
				}
				fmt.Fprintf(stdout, "%-24s %-8s %s\n%24s %s\n%24s ramdisk: %s\n", a.Name, abi, rel, "", img, "", patch.RamdiskState(img))
				continue
			}
		}
		fmt.Fprintf(stdout, "%-24s (%v)\n", a.Name, err)
	}
	return nil
}

func cmdStatus(args []string) error {
	fs := newFlags("status")
	var im imageFlags
	im.add(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	img, err := im.resolve()
	if err != nil {
		return err
	}
	rel, err := sdk.KernelRelease(filepath.Join(img, "kernel-ranchu"))
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "image:   %s\nkernel:  %s\nramdisk: %s\n", img, rel, patch.RamdiskState(img))
	return nil
}

func managerHint(variant, v string) string {
	if variant == release.SusfsVariant {
		return fmt.Sprintf("the KernelSU Next manager APK attached to the %s-%s release, then `avd-ksu susfs "+
			"--version %s` with the AVD running", variant, v, v)
	}
	if variant == "kernelsu" {
		return "the KernelSU manager (" + v + ") attached to the release"
	}
	return "the KernelSU Next manager (" + v + ") attached to the release"
}

func cmdPatch(args []string) error {
	fs := newFlags("patch")
	var im imageFlags
	im.add(fs)
	variant := fs.String("variant", "kernelsu", "ksu, ksun or ksun-susfs (or the full names)")
	ver := fs.String("version", "", "release version, e.g. v3.3.1 (default: latest)")
	out := fs.String("out", "", "write the patched ramdisk here instead of replacing the SDK one")
	allowShell := fs.Bool("allow-shell", false, "give adb shell root (ksud --allow-shell)")
	force := fs.Bool("force", false, "patch even where root is known not to work")
	assetsDir := fs.String("assets-dir", "", "local release assets (testing)")
	ko := fs.String("ko", "", "use this kernelsu.ko (testing)")
	ksud := fs.String("ksud", "", "use this host ksud (testing)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := validVariant(variant, release.Variants); err != nil {
		return err
	}
	img, err := im.resolve()
	if err != nil {
		return err
	}
	as, err := release.Open(*variant, *ver, *assetsDir, stdout)
	if err != nil {
		return err
	}
	res, err := patch.Patch(patch.Options{ImageDir: img, Assets: as, Out: *out, AllowShell: *allowShell,
		Force: *force, KoPath: *ko, KsudPath: *ksud, Log: stdout})
	if err != nil {
		return err
	}
	v := as.Version
	ksud16k := ""
	if res.Is16K && strings.HasPrefix(*variant, "kernelsu-next") && as.Has(patch.AndroidKsud(as)) {
		// The manager can neither install /data/adb/ksud nor grant root to Shell here (it has no
		// root itself until ksud exists). `ksud` installs the release's 16 KB aligned build from
		// adb shell, so that one step needs --allow-shell; afterwards the manager works.
		cmd := fmt.Sprintf("avd-ksu ksud --variant %s --version %s", *variant, v)
		fmt.Fprintln(stdout, "note: 16 KB image. The KernelSU-Next manager ships a ksud that is not 16 KB aligned; "+
			"`avd-ksu ksud` installs this release's 16 KB aligned one (see the steps below).")
		if *allowShell {
			ksud16k = fmt.Sprintf("     16 KB image: then run `%s`. Afterwards you can patch again\n"+
				"     without --allow-shell to turn root for adb shell off; root stays installed.\n", cmd)
		} else {
			ksud16k = "     16 KB image: the KernelSU-Next manager cannot install /data/adb/ksud here, and the step\n" +
				"     that does needs root for adb shell. Patch once with --allow-shell, boot it,\n" +
				fmt.Sprintf("     run `%s`, then come back to this ramdisk.\n", cmd)
		}
	}
	if !res.InPlace {
		fmt.Fprintf(stdout, "\nwrote %s\nNext steps:\n"+
			"  1. emulator -avd <name> -ramdisk \"%s\" -no-snapshot-load\n"+
			"  2. Install and open %s.\n%s"+
			"  3. Restart once so ksud's boot stages run: Reboot from the manager, or close the "+
			"emulator and start it again with the same command (if a reboot hangs).\n",
			res.Written, res.Written, managerHint(*variant, v), ksud16k)
		return nil
	}
	fmt.Fprintf(stdout, "\npatched %s\nEvery AVD using this system image is affected. Next steps:\n"+
		"  1. Cold boot the AVD (Device Manager > Cold Boot Now, or emulator -no-snapshot-load).\n"+
		"  2. Install and open %s.\n%s"+
		"     Then restart once: Reboot from the manager, or cold-boot it again.\n"+
		"  3. Undo any time with: avd-ksu restore --avd <name>\n", res.Written, managerHint(*variant, v), ksud16k)
	return nil
}

func cmdRestore(args []string) error {
	fs := newFlags("restore")
	var im imageFlags
	im.add(fs)
	if err := parse(fs, args); err != nil {
		return err
	}
	img, err := im.resolve()
	if err != nil {
		return err
	}
	if err := patch.Restore(img); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "restored stock ramdisk in %s; cold boot the AVD\n", img)
	return nil
}

func cmdKsud(args []string) error {
	fs := newFlags("ksud")
	serial := fs.String("serial", "", "adb serial, e.g. emulator-5554 (default: the only device)")
	variant := fs.String("variant", "kernelsu-next", "ksun or ksun-susfs (or the full names)")
	ver := fs.String("version", "", "release version (default: latest); use the one the AVD was patched with")
	assetsDir := fs.String("assets-dir", "", "local release assets (testing)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := validVariant(variant, []string{"kernelsu-next", release.SusfsVariant}); err != nil {
		return err
	}
	as, err := release.Open(*variant, *ver, *assetsDir, stdout)
	if err != nil {
		return err
	}
	adb := device.NewADB(*serial)
	adb.Log = stdout
	if err := ksu.InstallKsud(adb, as, stdout); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "installed /data/adb/ksud. Close the emulator and start it again (cold boot) so its boot "+
		"stages run; the manager and root for apps then work. You can now boot a ramdisk patched "+
		"without --allow-shell: ksud stays installed and root for adb shell goes off again.")
	return nil
}

func cmdSusfs(args []string) error {
	fs := newFlags("susfs")
	serial := fs.String("serial", "", "adb serial, e.g. emulator-5554 (default: the only device)")
	ver := fs.String("version", "", "kernelsu-next-susfs release version (default: latest)")
	push := fs.Bool("push", false, "only copy the module zip to the AVD's Download folder, to install it from the manager (no root needed)")
	remove := fs.Bool("remove", false, "unload it and stop loading it at boot")
	force := fs.Bool("force", false, "skip the check that the AVD runs kernelsu-next-susfs")
	assetsDir := fs.String("assets-dir", "", "local release assets (testing)")
	if err := parse(fs, args); err != nil {
		return err
	}
	adb := device.NewADB(*serial)
	adb.Log = stdout
	if *remove {
		return ksu.RemoveSusfs(adb, stdout)
	}
	as, err := release.Open(release.SusfsVariant, *ver, *assetsDir, stdout)
	if err != nil {
		return err
	}
	if *push {
		dest, err := ksu.PushSusfs(adb, as)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "copied %s to %s.\nIn the KernelSU-Next manager: Module > + > Downloads > pick the zip > OK, "+
			"then Reboot. The module card shows whether SUSFS loaded; disable or uninstall it there.\n",
			filepath.Base(dest), dest)
		return nil
	}
	if err := ksu.InstallSusfs(adb, as, *force, stdout); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "installed module %s: it loads at every boot and shows up in the manager's module list.\n"+
		"Remove with: avd-ksu susfs --remove\n", ksu.SusfsModuleID)
	return nil
}
