// Package sdk finds the Android SDK, the AVDs and their system images, and reads the kernel
// release of an x86_64 kernel-ranchu.
package sdk

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Root returns the Android SDK directory: $ANDROID_SDK_ROOT, $ANDROID_HOME, or the default
// install location of Android Studio.
func Root() (string, error) {
	for _, k := range []string{"ANDROID_SDK_ROOT", "ANDROID_HOME"} {
		if v := os.Getenv(k); v != "" && IsDir(v) {
			return v, nil
		}
	}
	home, _ := os.UserHomeDir()
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		local = home
	}
	for _, p := range []string{
		filepath.Join(local, "Android", "Sdk"),
		filepath.Join(home, "Library", "Android", "sdk"),
		filepath.Join(home, "Android", "Sdk"),
	} {
		if IsDir(p) {
			return p, nil
		}
	}
	return "", errors.New("Android SDK not found; set ANDROID_SDK_ROOT")
}

// AVDHome returns the directory that holds <name>.ini and <name>.avd/.
func AVDHome() string {
	if v := os.Getenv("ANDROID_AVD_HOME"); v != "" {
		return v
	}
	base := os.Getenv("ANDROID_USER_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".android")
	}
	return filepath.Join(base, "avd")
}

// ReadINI parses key=value lines; other lines are ignored.
func ReadINI(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out, sc.Err()
}

// AVD is one Android Virtual Device.
type AVD struct {
	Name   string
	Dir    string            // <name>.avd
	Config map[string]string // its config.ini
}

// ListAVDs returns the AVDs in AVDHome, sorted by name.
func ListAVDs() ([]AVD, error) {
	home := AVDHome()
	inis, err := filepath.Glob(filepath.Join(home, "*.ini"))
	if err != nil {
		return nil, err
	}
	sort.Slice(inis, func(i, j int) bool { return strings.ToLower(inis[i]) < strings.ToLower(inis[j]) })
	var avds []AVD
	for _, ini := range inis {
		name := strings.TrimSuffix(filepath.Base(ini), ".ini")
		dir := filepath.Join(home, name+".avd")
		if meta, err := ReadINI(ini); err == nil && meta["path"] != "" && IsDir(meta["path"]) {
			dir = meta["path"]
		}
		cfg, err := ReadINI(filepath.Join(dir, "config.ini"))
		if err != nil {
			continue
		}
		avds = append(avds, AVD{Name: name, Dir: dir, Config: cfg})
	}
	return avds, nil
}

// FindAVD returns the AVD with this name.
func FindAVD(name string) (AVD, error) {
	avds, err := ListAVDs()
	if err != nil {
		return AVD{}, err
	}
	var known []string
	for _, a := range avds {
		if a.Name == name {
			return a, nil
		}
		known = append(known, a.Name)
	}
	return AVD{}, fmt.Errorf("AVD %q not found in %s; known: %s", name, AVDHome(), strings.Join(known, ", "))
}

// ImageDir returns the AVD's system image directory (image.sysdir.1 under the SDK).
func (a AVD) ImageDir() (string, error) {
	sysdir := strings.Trim(strings.ReplaceAll(a.Config["image.sysdir.1"], `\`, "/"), "/")
	if sysdir == "" {
		return "", errors.New("AVD config has no image.sysdir.1")
	}
	root, err := Root()
	if err != nil {
		return "", err
	}
	p := filepath.Join(root, filepath.FromSlash(sysdir))
	if _, err := os.Stat(filepath.Join(p, "kernel-ranchu")); err != nil {
		return "", fmt.Errorf("%s has no kernel-ranchu", p)
	}
	return p, nil
}

// KernelRelease reads the release string ("6.6.66-android15-8-...") from an x86 bzImage.
func KernelRelease(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return ParseKernel(f, path)
}

// KernelHead is how much of the start of a bzImage ParseKernel needs at most.
const KernelHead = 0x10000

// ParseKernel reads the kernel release from the start of an x86 bzImage; path is for messages.
func ParseKernel(r io.Reader, path string) (string, error) {
	d := make([]byte, KernelHead)
	n, err := io.ReadFull(r, d)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	d = d[:n]
	if len(d) < 0x210 || string(d[0x202:0x206]) != "HdrS" {
		return "", fmt.Errorf("%s is not an x86 bzImage (arm64 AVDs are not supported)", path)
	}
	off := int(binary.LittleEndian.Uint16(d[0x20E:])) + 0x200
	if off >= len(d) {
		return "", fmt.Errorf("%s: kernel version string out of range", path)
	}
	end := bytes.IndexByte(d[off:], 0)
	if end < 0 {
		return "", fmt.Errorf("%s: unterminated kernel version string", path)
	}
	rel, _, _ := strings.Cut(string(d[off:off+end]), " ")
	return rel, nil
}

// PageSize16K reports whether the image boots with 16 KB pages (page_shift=14 in its cmdline).
func PageSize16K(imageDir string) bool {
	b, err := os.ReadFile(filepath.Join(imageDir, "kernel_cmdline.txt"))
	return err == nil && bytes.Contains(b, []byte("page_shift=14"))
}

// Exe returns the path of an SDK tool such as platform-tools/adb or emulator/emulator, adding
// .exe on Windows.
func Exe(parts ...string) (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	p := filepath.Join(append([]string{root}, parts...)...) + exeSuffix
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("%s not found (install it in the SDK Manager)", p)
	}
	return p, nil
}

func IsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
