package avdmgr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/flow"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/proc"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/sdk"
)

// ErrNoTools: the SDK has no sdkmanager/avdmanager.
var ErrNoTools = errors.New("Android SDK Command-line Tools are not installed (Android Studio: SDK Manager > SDK Tools)")

// ErrNoJava: the command-line tools need Java 17 or newer.
var ErrNoJava = errors.New("Java 17 or newer not found; install Android Studio or set JAVA_HOME")

// ToolsDir returns the bin directory of the command-line tools ("latest" if there).
func ToolsDir(root string) (string, error) {
	dirs, _ := filepath.Glob(filepath.Join(root, "cmdline-tools", "*", "bin"))
	sort.Sort(sort.Reverse(sort.StringSlice(dirs))) // "latest" sorts after every version number
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, "avdmanager"+scriptExt())); err == nil {
			return d, nil
		}
	}
	return "", ErrNoTools
}

func scriptExt() string {
	if runtime.GOOS == "windows" {
		return ".bat"
	}
	return ""
}

var javaVersion = regexp.MustCompile(`version "(\d+)`)

// javaHome finds a Java 17+ for the tools: $JAVA_HOME, java in PATH, or the one inside Android
// Studio. "" with a nil error means the java in PATH.
func javaHome() (string, error) {
	home, _ := os.UserHomeDir()
	dirs := []string{os.Getenv("JAVA_HOME"), ""}
	for _, g := range []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Android", "Android Studio*", "jbr"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Android Studio*", "jbr"),
		filepath.Join(home, "android-studio", "jbr"),
		"/opt/android-studio/jbr", "/usr/local/android-studio/jbr", "/snap/android-studio/current/jbr",
	} {
		found, _ := filepath.Glob(g)
		dirs = append(dirs, found...)
	}
	for i, d := range dirs {
		exe := "java"
		if d != "" {
			exe = filepath.Join(d, "bin", "java")
		} else if i == 0 {
			continue // no JAVA_HOME
		}
		c := exec.Command(exe, "-version")
		proc.HideWindow(c)
		out, err := c.CombinedOutput()
		if m := javaVersion.FindSubmatch(out); err == nil && m != nil {
			if v, _ := strconv.Atoi(string(m[1])); v >= 17 {
				return d, nil
			}
		}
	}
	return "", ErrNoJava
}

// Check reports whether images can be installed and AVDs created here.
func Check(root string) error {
	if _, err := ToolsDir(root); err != nil {
		return err
	}
	_, err := javaHome()
	return err
}

// tail keeps the last output lines for an error message, and reports progress.
type tail struct {
	log     io.Writer
	percent func(int)
	line    []byte
	last    []string
	shown   int
}

var percentRe = regexp.MustCompile(`(\d{1,3})%`)

func (t *tail) Write(p []byte) (int, error) {
	for _, c := range p {
		if c != '\n' && c != '\r' {
			t.line = append(t.line, c)
			continue
		}
		t.flush()
	}
	return len(p), nil
}

// flush handles one line. Lines ended by a carriage return are redrawn progress bars: they become
// percent calls, not log lines.
func (t *tail) flush() {
	s := strings.TrimSpace(string(t.line))
	t.line = t.line[:0]
	if s == "" {
		return
	}
	if m := percentRe.FindStringSubmatch(s); m != nil {
		if n, _ := strconv.Atoi(m[1]); n != t.shown && n <= 100 {
			t.shown = n
			if t.percent != nil {
				t.percent(n)
			}
		}
		return
	}
	fmt.Fprintf(t.log, "  %s\n", s)
	if t.last = append(t.last, s); len(t.last) > 4 {
		t.last = t.last[1:]
	}
}

// run runs one of the SDK's scripts. stdin is what to answer (nothing: every question gets EOF).
func run(ctx context.Context, tools, java, name, stdin string, log io.Writer, percent func(int), args ...string) (*tail, error) {
	fmt.Fprintf(log, "$ %s %s\n", name, strings.Join(args, " "))
	c := proc.Script(ctx, filepath.Join(tools, name+scriptExt()), args...)
	c.Env = os.Environ()
	if java != "" {
		c.Env = append(c.Env, "JAVA_HOME="+java)
	}
	t := &tail{log: log, percent: percent, shown: -1}
	c.Stdin = strings.NewReader(stdin)
	c.Stdout, c.Stderr = t, t
	c.WaitDelay = 5 * time.Second
	err := c.Run()
	t.flush()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return t, err
}

// watchDownload reports the progress of the Android CLI behind newer sdkmanagers, which prints it
// only to a terminal: it downloads into <sdk>/.sdk/arch/<hash>.part.
func watchDownload(ctx context.Context, root string, size int64, every time.Duration, percent func(int)) {
	start, shown := time.Now(), -1
	for size > 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		parts, _ := filepath.Glob(filepath.Join(root, ".sdk", "arch", "*.part"))
		for _, p := range parts {
			st, err := os.Stat(p)
			if err != nil || st.ModTime().Before(start) {
				continue // left by an earlier, interrupted download
			}
			if n := int(min(st.Size()*100/size, 100)); n > shown {
				shown = n
				percent(n)
			}
		}
	}
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,60}$`)

// CreateOptions of one new AVD.
type CreateOptions struct {
	Name    string
	Package string
	// AcceptLicense: the user agreed to the package's license, shown to them before.
	AcceptLicense bool
}

// Create downloads the image when it is missing and creates the AVD. Steps: image, create.
func Create(ctx context.Context, o CreateOptions, cat *Catalog, ui flow.UI) error {
	if !nameRe.MatchString(o.Name) || strings.Trim(o.Name, ".") == "" {
		return errors.New("a name can only have letters, digits, dots, dashes and underscores")
	}
	if !packageRe.MatchString(o.Package) {
		return fmt.Errorf("unknown system image %q", o.Package)
	}
	root, err := sdk.Root()
	if err != nil {
		return err
	}
	// Windows file names ignore case, and a leftover <name>.avd must not be overwritten either.
	ents, _ := os.ReadDir(sdk.AVDHome())
	for _, e := range ents {
		if strings.EqualFold(e.Name(), o.Name+".avd") || strings.EqualFold(e.Name(), o.Name+".ini") {
			return fmt.Errorf("an emulator named %s already exists", o.Name)
		}
	}
	tools, err := ToolsDir(root)
	if err != nil {
		return err
	}
	java, err := javaHome()
	if err != nil {
		return err
	}
	step := func(id string, f func() error) error {
		ui.Event(flow.Event{Step: id, Status: flow.Running})
		if err := f(); err != nil {
			ui.Event(flow.Event{Step: id, Status: flow.Failed, Message: err.Error()})
			return err
		}
		ui.Event(flow.Event{Step: id, Status: flow.Done})
		return nil
	}
	img := packageDir(root, o.Package)
	if !sdk.IsDir(img) {
		answer := ""
		lic, ok := cat.License(o.Package)
		if !ok {
			return fmt.Errorf("no license found for %s", o.Package)
		}
		if !lic.Accepted(root) {
			if !o.AcceptLicense {
				return errors.New("the Android SDK license has to be accepted first")
			}
			// Older sdkmanagers ask; newer ones do not. One answer: a second, different license
			// was not shown to the user, so its question gets no answer and the install stops.
			answer = "y\n"
		}
		if err := step("image", func() error {
			percent := func(n int) {
				ui.Event(flow.Event{Step: "image", Status: flow.Running, Message: strconv.Itoa(n) + "%"})
			}
			wctx, stop := context.WithCancel(ctx)
			go watchDownload(wctx, root, cat.size(o.Package), 2*time.Second, percent)
			t, err := run(ctx, tools, java, "sdkmanager", answer, ui, percent, "--install", o.Package)
			stop()
			if err == nil {
				_, err = os.Stat(filepath.Join(img, "kernel-ranchu"))
			}
			if err != nil && ctx.Err() == nil {
				return fmt.Errorf("the system image was not installed: %s (%w)", strings.Join(t.last, " / "), err)
			}
			return err
		}); err != nil {
			return err
		}
	}
	return step("create", func() error {
		t, err := run(ctx, tools, java, "avdmanager", "", ui, nil, "create", "avd", "-n", o.Name, "-k", o.Package, "-d", "pixel_6")
		if err != nil {
			return fmt.Errorf("avdmanager: %s (%w)", strings.Join(t.last, " / "), err)
		}
		// avdmanager's script can exit with 0 without doing anything (e.g. an unsuitable Java).
		avd, err := sdk.FindAVD(o.Name)
		if err != nil {
			return fmt.Errorf("avdmanager did not create it: %s", strings.Join(t.last, " / "))
		}
		return tune(filepath.Join(avd.Dir, "config.ini"), o.Name)
	})
}

// tune replaces avdmanager's defaults that make a poor emulator: 2 GB RAM, no PC keyboard, no GPU.
func tune(path, name string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	set := map[string]string{"avd.ini.displayname": name, "hw.ramSize": "4096", "hw.keyboard": "yes", "hw.gpu.enabled": "yes", "hw.gpu.mode": "auto"}
	var out bytes.Buffer
	for _, l := range strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")), "\n") {
		if k, _, ok := strings.Cut(l, "="); ok {
			if _, ours := set[strings.TrimSpace(k)]; ours {
				continue
			}
		}
		out.WriteString(l + "\n")
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.WriteString(k + "=" + set[k] + "\n")
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}
