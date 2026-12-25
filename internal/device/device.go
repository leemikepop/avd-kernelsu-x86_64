// Package device talks to a running AVD through adb, and starts and stops the emulator.
package device

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
	Serial string    // "" = the only device
	Log    io.Writer // when set, every command and its output is written here (nil = silent)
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
func (a *ADB) Try(args ...string) (string, error) { return a.run(a.Log, args...) }

// run is Try with the log chosen by the caller (nil for polling, which would flood the log).
func (a *ADB) run(log io.Writer, args ...string) (string, error) {
	var out, errb bytes.Buffer
	c := a.cmd(args...)
	c.Stdout, c.Stderr = &out, &errb
	if log != nil {
		fmt.Fprintf(log, "$ %s\n", CommandLine(c.Args))
	}
	err := c.Run()
	s := strings.ReplaceAll(out.String(), "\r", "")
	if log != nil {
		logOutput(log, s+strings.ReplaceAll(errb.String(), "\r", ""))
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(s)
		}
		if log != nil {
			fmt.Fprintf(log, "  (%v)\n", err)
		}
		return s, fmt.Errorf("adb %s failed: %s", strings.Join(args, " "), msg)
	}
	return s, nil
}

// maxLogLines caps how much of one command's output goes to the log.
const maxLogLines = 20

// logOutput writes a command's output indented, at most maxLogLines lines.
func logOutput(w io.Writer, out string) {
	out = strings.TrimRight(out, "\n ")
	if out == "" {
		return
	}
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if i == maxLogLines {
			fmt.Fprintf(w, "  ... (%d more lines)\n", len(lines)-i)
			break
		}
		fmt.Fprintf(w, "  %s\n", l)
	}
}

// CommandLine formats argv as one command line that can be pasted into a terminal: arguments
// with spaces or quotes go in double quotes (backslashes stay as they are, for Windows paths).
func CommandLine(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		if a == "" || strings.ContainsAny(a, " \t\"'") {
			q[i] = `"` + strings.ReplaceAll(a, `"`, `\"`) + `"`
		} else {
			q[i] = a
		}
	}
	return strings.Join(q, " ")
}

// Shell runs a command in adb shell.
func (a *ADB) Shell(command string) (string, error) { return a.Try("shell", command) }

// poll runs a shell command without logging it.
func (a *ADB) poll(command string) (string, error) { return a.run(nil, "shell", command) }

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
	if a.Log != nil {
		fmt.Fprintln(a.Log, "# script to run as root:")
		for _, l := range strings.Split(strings.TrimRight(script, "\n"), "\n") {
			fmt.Fprintf(a.Log, "#   %s\n", l)
		}
	}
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
	if a.Log != nil {
		fmt.Fprintf(a.Log, "# waiting for the boot: %s every 3 s until it prints 1, then `pm path android`\n",
			CommandLine(a.cmd("shell", "getprop sys.boot_completed").Args))
	}
	for {
		out, _ := a.poll("getprop sys.boot_completed")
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
		if _, err := a.poll("pm path android"); err == nil {
			if a.Log != nil {
				fmt.Fprintln(a.Log, "# booted")
			}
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
	out, _ := a.poll("dumpsys window")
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
	AVD     string
	Port    int
	Cmd     *exec.Cmd
	CmdLine string // the emulator command, for the log
	ADB     *ADB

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
// a visible window; wipe erases the AVD's user data first. Its output goes to logPath. It keeps running when avd-ksu exits.
func StartEmulator(avd, ramdisk, logPath string, wipe bool) (*Emulator, error) {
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
	if wipe {
		args = append(args, "-wipe-data")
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
	e := &Emulator{AVD: avd, Port: port, Cmd: c, CmdLine: CommandLine(c.Args), ADB: NewADB(fmt.Sprintf("emulator-%d", port)),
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
	return CommandLine([]string{exe, "-avd", avd, "-ramdisk", ramdisk, "-no-snapshot-load"})
}
