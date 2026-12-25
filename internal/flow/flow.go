// Package flow runs the one-click setup: patch, boot, install the manager, restart, and for the
// SUSFS preview install the module. The CLI (`avd-ksu setup`) and the web UI share it.
package flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/device"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/ksu"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/patch"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/release"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/sdk"
)

const bootTimeout = 8 * time.Minute

// Options of one setup run.
type Options struct {
	AVD        string
	Variant    string
	Version    string // "" = latest
	AllowShell bool   // let this tool use root for adb shell (a second ramdisk, used during setup only)
	InPlace    bool   // replace the SDK ramdisk.img instead of writing our own file
	Wipe       bool   // erase the AVD's user data on the first boot
	AssetsDir  string // hidden: local release assets
}

// Status of a step.
const (
	Running = "running"
	Done    = "done"
	Failed  = "failed"
	Waiting = "waiting" // the user has to do something; Continue() resumes
	Info    = "info"
)

// Event reports progress. Step is a stable id; Message is for people.
type Event struct {
	Step    string `json:"step"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// UI receives events and log lines, and waits for the user.
type UI interface {
	Event(Event)
	io.Writer // log lines
	// WaitUser shows msg and blocks until the user confirms or ctx ends.
	WaitUser(ctx context.Context, msg string) error
}

// Manager describes a variant's manager app.
type Manager struct {
	Pattern string // asset name pattern
	Package string
}

// Managers by variant.
var Managers = map[string]Manager{
	"kernelsu":            {"KernelSU_v*.apk", "me.weishu.kernelsu"},
	"kernelsu-next":       {"KernelSU_Next_v*.apk", "com.rifsxd.ksunext"},
	"kernelsu-next-susfs": {"KernelSU_Next_v*.apk", "com.rifsxd.ksunext"},
}

// managerAPK picks the release's manager APK (never a "-spoofed" build).
func managerAPK(as *release.Assets) string {
	m := Managers[as.Variant]
	for _, n := range as.Names() {
		if ok, _ := filepath.Match(m.Pattern, n); ok && !strings.Contains(n, "spoofed") {
			return n
		}
	}
	return ""
}

// DataDir holds our patched ramdisks and state.json: <user config dir>/avd-ksu.
func DataDir() string {
	if v := os.Getenv("AVD_KSU_DATA"); v != "" {
		return v
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "avd-ksu")
}

// Setup is what a finished run leaves for an AVD (state.json).
type Setup struct {
	Variant string    `json:"variant"`
	Version string    `json:"version"`
	Ramdisk string    `json:"ramdisk"` // "" when the SDK ramdisk was patched in place
	InPlace bool      `json:"in_place"`
	When    time.Time `json:"when"`
}

var stateMu sync.Mutex

// LoadState returns the recorded setups by AVD name.
func LoadState() map[string]Setup {
	stateMu.Lock()
	defer stateMu.Unlock()
	m := map[string]Setup{}
	if b, err := os.ReadFile(filepath.Join(DataDir(), "state.json")); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

// SaveSetup records (or with s == nil forgets) the setup of an AVD.
func SaveSetup(avd string, s *Setup) error {
	m := LoadState()
	stateMu.Lock()
	defer stateMu.Unlock()
	if s == nil {
		delete(m, avd)
	} else {
		m[avd] = *s
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.MkdirAll(DataDir(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(DataDir(), "state.json"), b, 0o644)
}

// Plan is what a setup will do, worked out before anything changes.
type Plan struct {
	Opts      Options
	ImageDir  string
	Assets    *release.Assets
	Target    patch.Target
	Is16K     bool
	APK       string // asset name
	Ramdisk   string // the final ramdisk ("" = in place)
	ShellDisk string // the setup-only ramdisk with root for adb shell ("" = none)
}

// NeedsShell reports whether a setup has steps that only root for adb shell can do unattended:
// installing the SUSFS module, and KernelSU-Next's ksud on 16 KB images.
func NeedsShell(variant string, is16K bool) bool {
	return variant == release.SusfsVariant || is16K && strings.HasPrefix(variant, "kernelsu-next")
}

func ramdiskPath(o Options, version string, shell bool) string {
	name := fmt.Sprintf("%s-%s-%s", o.AVD, o.Variant, version)
	if shell {
		name += "-shell"
	}
	return filepath.Join(DataDir(), "ramdisks", name+".img")
}

// Prepare checks everything that can be checked before touching the AVD.
func Prepare(o Options, log io.Writer) (*Plan, error) {
	if _, ok := Managers[o.Variant]; !ok {
		return nil, fmt.Errorf("unknown variant %q", o.Variant)
	}
	if _, err := sdk.Exe("emulator", "emulator"); err != nil {
		return nil, err
	}
	if _, err := sdk.Exe("platform-tools", "adb"); err != nil {
		return nil, err
	}
	avd, err := sdk.FindAVD(o.AVD)
	if err != nil {
		return nil, err
	}
	img, err := avd.ImageDir()
	if err != nil {
		return nil, err
	}
	for serial, name := range device.RunningAVDs() {
		if name == o.AVD {
			return nil, fmt.Errorf("%s is running (%s): close it first", o.AVD, serial)
		}
	}
	rel, err := sdk.KernelRelease(filepath.Join(img, "kernel-ranchu"))
	if err != nil {
		return nil, err
	}
	as, err := release.Open(o.Variant, o.Version, o.AssetsDir, log)
	if err != nil {
		return nil, err
	}
	ts, err := patch.LoadTargets(as)
	if err != nil {
		return nil, err
	}
	t, err := ts.Match(rel)
	if err != nil {
		return nil, err
	}
	p := &Plan{Opts: o, ImageDir: img, Assets: as, Target: t, Is16K: sdk.PageSize16K(img), APK: managerAPK(as)}
	if p.APK == "" {
		return nil, fmt.Errorf("%s %s has no manager APK attached; use a newer release", o.Variant, as.Version)
	}
	next := strings.HasPrefix(o.Variant, "kernelsu-next")
	if next && p.Is16K {
		if !as.Has(patch.AndroidKsud(as)) {
			return nil, fmt.Errorf("16 KB image: %s %s has no 16 KB aligned ksud, so root cannot work here", o.Variant, as.Version)
		}
		if !o.AllowShell {
			return nil, errors.New("16 KB image: the KernelSU-Next manager cannot install ksud (or modules) here, " +
				"so this tool has to do it with root for adb shell. Allow adb shell root and start again")
		}
	}
	if o.Variant == release.SusfsVariant && !as.Has(ksu.SusfsZip(as.Version)) {
		return nil, fmt.Errorf("%s %s has no %s", o.Variant, as.Version, ksu.SusfsZip(as.Version))
	}
	if !o.InPlace {
		p.Ramdisk = ramdiskPath(o, as.Version, false)
	}
	if o.AllowShell {
		p.ShellDisk = ramdiskPath(o, as.Version, true)
	}
	return p, nil
}

// runner carries one run's state.
type runner struct {
	ctx context.Context
	ui  UI
	p   *Plan
	emu *device.Emulator
}

func (r *runner) step(id, msg string, f func() error) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	r.ui.Event(Event{id, Running, msg})
	if err := f(); err != nil {
		r.ui.Event(Event{id, Failed, err.Error()})
		return err
	}
	r.ui.Event(Event{id, Done, msg})
	return nil
}

// boot starts the emulator with a ramdisk ("" = the image's own) and waits for it.
func (r *runner) boot(ramdisk string, wipe bool) error {
	logPath := EmulatorLog(r.p.Opts.AVD)
	e, err := device.StartEmulator(r.p.Opts.AVD, ramdisk, logPath, wipe)
	if err != nil {
		return err
	}
	r.emu = e
	e.ADB.Log = r.ui // show every adb command and its output
	fmt.Fprintf(r.ui, "$ %s\n", e.CmdLine)
	fmt.Fprintf(r.ui, "  emulator %s started on port %d (its output: %s)\n", r.p.Opts.AVD, e.Port, logPath)
	return e.ADB.WaitBoot(r.ctx, bootTimeout, e.Exited())
}

func (r *runner) stop() {
	if r.emu != nil {
		r.emu.Stop()
		r.emu = nil
	}
}

// Run executes the plan. On success the emulator keeps running with the final ramdisk.
func Run(ctx context.Context, p *Plan, ui UI) (err error) {
	r := &runner{ctx: ctx, ui: ui, p: p}
	o, as := p.Opts, p.Assets
	defer func() {
		if err != nil {
			r.stop() // sync first, so a half-written /data/adb/ksud is not left truncated
		}
	}()
	setupDisk := p.Ramdisk
	if p.ShellDisk != "" {
		setupDisk = p.ShellDisk
	}

	// 1. Patch.
	if err = r.step("patch", "Patch the ramdisk", func() error {
		final := patch.Options{ImageDir: p.ImageDir, Assets: as, Out: p.Ramdisk, Log: ui}
		if _, err := patch.Patch(final); err != nil {
			return err
		}
		if p.ShellDisk != "" {
			shell := final
			shell.Out, shell.AllowShell = p.ShellDisk, true
			_, err := patch.Patch(shell)
			return err
		}
		return nil
	}); err != nil {
		return err
	}

	// 2. First boot, manager, ksud.
	if err = r.step("boot1", "Start the emulator", func() error { return r.boot(setupDisk, o.Wipe) }); err != nil {
		return err
	}
	adb := r.emu.ADB
	mgr := Managers[o.Variant]
	if err = r.step("manager", "Install the manager app", func() error {
		apk, err := as.Get(p.APK)
		if err != nil {
			return err
		}
		return adb.Install(apk)
	}); err != nil {
		return err
	}
	if err = r.step("open", "Open the manager", func() error {
		if err := adb.Launch(mgr.Package); err != nil {
			return err
		}
		for i := 0; i < 12 && !adb.Foreground(mgr.Package); i++ {
			if err := sleepCtx(ctx, 5*time.Second); err != nil {
				return err
			}
		}
		// The manager writes /data/adb/ksud when it opens.
		return sleepCtx(ctx, 10*time.Second)
	}); err != nil {
		return err
	}
	if p.Is16K && strings.HasPrefix(o.Variant, "kernelsu-next") {
		if err = r.step("ksud", "Install the 16 KB aligned ksud", func() error {
			return ksu.InstallKsud(adb, as, ui)
		}); err != nil {
			return err
		}
	}

	// 3. Cold restart so ksud's boot stages run.
	if err = r.step("boot2", "Restart the emulator", func() error {
		r.stop()
		return r.boot(setupDisk, false)
	}); err != nil {
		return err
	}
	adb = r.emu.ADB
	if err = r.step("verify", "Check root", func() error {
		if p.ShellDisk != "" {
			if !adb.HasShellRoot() {
				return errors.New("`su` did not give root after the restart; see the log")
			}
			return nil
		}
		if out, _ := adb.Shell("grep -w kernelsu /proc/modules"); strings.Contains(out, "kernelsu") {
			fmt.Fprintln(ui, "# the kernelsu module is loaded; the manager's home screen shows Working")
		} else {
			fmt.Fprintln(ui, "note: kernelsu is not listed in /proc/modules; check the manager's home screen")
		}
		return nil
	}); err != nil {
		return err
	}

	// 4. SUSFS.
	if o.Variant == release.SusfsVariant {
		if p.ShellDisk != "" {
			err = r.step("susfs", "Install the SUSFS module", func() error {
				return ksu.InstallSusfs(adb, as, false, ui)
			})
		} else {
			err = r.step("susfs", "Install the SUSFS module", func() error {
				dest, err := ksu.PushSusfs(adb, as)
				if err != nil {
					return err
				}
				ui.Event(Event{"susfs", Waiting, "In the manager: Module > + > Downloads > " + filepath.Base(dest) +
					" > OK. Do not reboot from the manager; press Continue when the module is installed."})
				return ui.WaitUser(ctx, "SUSFS module installed in the manager?")
			})
		}
		if err != nil {
			return err
		}
	}

	// 5. Final boot without root for adb shell (and with a newly installed module loaded).
	if p.ShellDisk != "" || o.Variant == release.SusfsVariant {
		if err = r.step("boot3", "Restart with the final ramdisk", func() error {
			r.stop()
			return r.boot(p.Ramdisk, false)
		}); err != nil {
			return err
		}
		if o.Variant == release.SusfsVariant {
			fmt.Fprintln(ui, "SUSFS hides itself from adb shell: the SUSFS card in the manager's module list shows whether it loaded.")
		}
	}

	_ = SaveSetup(o.AVD, &Setup{Variant: o.Variant, Version: as.Version, Ramdisk: p.Ramdisk, InPlace: o.InPlace, When: time.Now()})
	if p.ShellDisk != "" {
		os.Remove(p.ShellDisk) // root for adb shell is only for setup
	}
	done := "Done. The emulator keeps running with root."
	if p.Ramdisk != "" {
		done += " Start it later with avd-ksu (Start), or: " + device.LaunchCommand(o.AVD, p.Ramdisk)
	} else {
		done += " The SDK ramdisk is patched: a cold boot from Android Studio has root."
	}
	ui.Event(Event{"finish", Done, done})
	return nil
}

// EmulatorLog is where the emulator's output of an AVD goes.
func EmulatorLog(avd string) string { return filepath.Join(DataDir(), "logs", "emulator-"+avd+".log") }

// Start boots an AVD with its recorded ramdisk.
func Start(avd string) (*device.Emulator, error) {
	s, ok := LoadState()[avd]
	ramdisk := ""
	if ok && !s.InPlace {
		if _, err := os.Stat(s.Ramdisk); err != nil {
			return nil, fmt.Errorf("the patched ramdisk %s is gone; run the setup again", s.Ramdisk)
		}
		ramdisk = s.Ramdisk
	}
	return device.StartEmulator(avd, ramdisk, EmulatorLog(avd), false)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
