// Package device talks to a running AVD through adb, and starts and stops the emulator.
package device

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/proc"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/sdk"
)

// ADB runs adb against one device.
type ADB struct {
	Exe    string
	Serial string // "" = the only device
}

// NewADB uses the SDK's platform-tools/adb, or adb from PATH.
func NewADB(serial string) *ADB {
	exe, err := sdk.Exe("platform-tools", "adb")
	if err != nil {
		exe = "adb"
	}
	return &ADB{Exe: exe, Serial: serial}
}

func (a *ADB) cmd(args ...string) *exec.Cmd {
	if a.Serial != "" {
		args = append([]string{"-s", a.Serial}, args...)
	}
	c := exec.Command(a.Exe, args...)
	proc.HideWindow(c)
	return c
}

// Try runs adb and returns its stdout (CR removed) and an error on a non-zero exit.
func (a *ADB) Try(args ...string) (string, error) {
	var out, errb bytes.Buffer
	c := a.cmd(args...)
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	s := strings.ReplaceAll(out.String(), "\r", "")
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(s)
		}
		return s, fmt.Errorf("adb %s failed: %s", strings.Join(args, " "), msg)
	}
	return s, nil
}

// Shell runs a command in adb shell.
func (a *ADB) Shell(command string) (string, error) { return a.Try("shell", command) }

// Root runs a shell script as root through `su` (needs root for adb shell).
func (a *ADB) Root(script string) (string, error) {
	f, err := os.CreateTemp("", "avd-ksu-*.sh")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(script); err != nil {
		f.Close()
		return "", err
	}
	f.Close()
	if _, err := a.Try("push", f.Name(), "/data/local/tmp/avd-ksu-root.sh"); err != nil {
		return "", err
	}
	return a.Shell("su -c 'sh /data/local/tmp/avd-ksu-root.sh; rm -f /data/local/tmp/avd-ksu-root.sh'")
}

// HasShellRoot reports whether `su` in adb shell gives uid 0.
func (a *ADB) HasShellRoot() bool {
	out, err := a.Shell("su -c 'id -u'")
	return err == nil && strings.TrimSpace(out) == "0"
}

// PageSize returns the running system's page size.
func (a *ADB) PageSize() (int, error) {
	out, err := a.Shell("getconf PAGESIZE")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// Sync flushes /data. Do this before killing the emulator: the manager (re)writes /data/adb/ksud
// when opened, and an unsynced ksud comes back truncated ("Exec format error", no root).
func (a *ADB) Sync() error {
	_, err := a.Shell("sync")
	return err
}

// Install installs an APK (replacing an existing install).
func (a *ADB) Install(apk string) error {
	_, err := a.Try("install", "-r", apk)
	return err
}

// ErrEmulatorExited: the emulator process ended (its window was closed, or it crashed).
var ErrEmulatorExited = errors.New("the emulator closed")

// sleep waits d, or returns early when ctx is done or exited is closed.
func sleep(ctx context.Context, exited <-chan struct{}, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-exited:
		return ErrEmulatorExited
	case <-time.After(d):
		return nil
	}
}

// WaitBoot waits for sys.boot_completed and the package manager. exited may be nil.
func (a *ADB) WaitBoot(ctx context.Context, timeout time.Duration, exited <-chan struct{}) error {
	deadline := time.Now().Add(timeout)
	for {
		out, _ := a.Shell("getprop sys.boot_completed")
		if strings.TrimSpace(out) == "1" {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("the emulator did not finish booting in time")
		}
		if err := sleep(ctx, exited, 3*time.Second); err != nil {
			return err
		}
	}
	for time.Now().Before(deadline) {
		if _, err := a.Shell("pm path android"); err == nil {
			return nil
		}
		if err := sleep(ctx, exited, 3*time.Second); err != nil {
			return err
		}
	}
	return errors.New("the package manager did not come up in time")
}

// Foreground reports whether pkg owns the focused window.
func (a *ADB) Foreground(pkg string) bool {
	out, _ := a.Shell("dumpsys window")
	return regexp.MustCompile(`mCurrentFocus=.*` + regexp.QuoteMeta(pkg)).MatchString(out)
}

// Launch starts an app's launcher activity.
func (a *ADB) Launch(pkg string) error {
	_, err := a.Shell("monkey -p " + pkg + " -c android.intent.category.LAUNCHER 1")
	return err
}

// PushRetry copies a file, retrying while shared storage is not mounted yet after boot.
func (a *ADB) PushRetry(src, dest string, tries int) error {
	var err error
	for i := 0; i < tries; i++ {
		if _, err = a.Try("push", src, dest); err == nil {
			return nil
		}
		time.Sleep(3 * time.Second)
	}
	return err
}

// Emulator is a running emulator started by this tool.
type Emulator struct {
	AVD  string
	Port int
	Cmd  *exec.Cmd
	ADB  *ADB

	exited chan struct{}
}

// FreePort returns an even console port in 5554..5682 whose console and adb ports are free.
func FreePort() (int, error) {
	for p := 5554; p <= 5682; p += 2 {
		if portFree(p) && portFree(p+1) {
			return p, nil
		}
	}
	return 0, errors.New("no free emulator port in 5554-5682")
}

func portFree(p int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// StartEmulator boots the AVD (with a patched ramdisk when ramdisk != "") on a free port, with
// a visible window. Its output goes to logPath. It keeps running when avd-ksu exits.
func StartEmulator(avd, ramdisk, logPath string) (*Emulator, error) {
	exe, err := sdk.Exe("emulator", "emulator")
	if err != nil {
		return nil, err
	}
	port, err := FreePort()
	if err != nil {
		return nil, err
	}
	args := []string{"-avd", avd, "-no-snapshot-load", "-port", strconv.Itoa(port)}
	if ramdisk != "" {
		abs, err := filepath.Abs(ramdisk)
		if err != nil {
			return nil, err
		}
		args = append(args, "-ramdisk", abs)
	}
	// Hidden: extra emulator options, e.g. "-no-window -no-audio" for automated tests.
	args = append(args, strings.Fields(os.Getenv("AVD_KSU_EMULATOR_ARGS"))...)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	defer lf.Close() // the child keeps its own handle
	c := exec.Command(exe, args...)
	c.Stdout, c.Stderr = lf, lf
	proc.Detach(c)
	if err := c.Start(); err != nil {
		return nil, err
	}
	e := &Emulator{AVD: avd, Port: port, Cmd: c, ADB: NewADB(fmt.Sprintf("emulator-%d", port)),
		exited: make(chan struct{})}
	go func() { c.Wait(); close(e.exited) }()
	return e, nil
}

// Exited is closed when the emulator process ends.
func (e *Emulator) Exited() <-chan struct{} { return e.exited }

// Stop syncs /data and shuts the emulator down (killing it if it does not exit).
func (e *Emulator) Stop() {
	e.ADB.Sync()
	e.ADB.Try("emu", "kill")
	select {
	case <-e.exited:
	case <-time.After(40 * time.Second):
		e.Cmd.Process.Kill()
		<-e.exited
	}
	time.Sleep(2 * time.Second)
}

// RunningAVDs maps the serial of every running emulator to its AVD name.
func RunningAVDs() map[string]string {
	a := NewADB("")
	out, err := a.Try("devices")
	m := map[string]string{}
	if err != nil {
		return m
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.HasPrefix(f[0], "emulator-") {
			name, _ := (&ADB{Exe: a.Exe, Serial: f[0]}).Try("emu", "avd", "name")
			m[f[0]] = strings.TrimSpace(strings.SplitN(name, "\n", 2)[0])
		}
	}
	return m
}

// LaunchCommand is the command line that boots the AVD with a patched ramdisk.
func LaunchCommand(avd, ramdisk string) string {
	exe, err := sdk.Exe("emulator", "emulator")
	if err != nil {
		exe = "emulator"
	}
	return fmt.Sprintf("%q -avd %s -ramdisk %q -no-snapshot-load", exe, avd, ramdisk)
}
