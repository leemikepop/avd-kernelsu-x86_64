package avdmgr

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/flow"
)

func bzImage(release string) []byte {
	b := make([]byte, 0x20000)
	copy(b[0x202:], "HdrS")
	binary.LittleEndian.PutUint16(b[0x20E:], 0x3000)
	copy(b[0x3200:], release+" (build@host) #1\x00")
	return b
}

func imageZip(t *testing.T, release string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	pad, _ := z.CreateHeader(&zip.FileHeader{Name: "x86_64/system.img", Method: zip.Store})
	pad.Write(make([]byte, 3*blockSize))
	k, _ := z.Create("x86_64/kernel-ranchu")
	k.Write(bzImage(release))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const listXML = `<r><license id="lic" type="text">Terms
  one
two

end</license>
<remotePackage path="system-images;android-36;google_apis_playstore;x86_64"><uses-license ref="lic"/><channelRef ref="channel-0"/><archives><archive><complete><size>7</size><url>36.zip</url></complete></archive></archives></remotePackage>
<remotePackage path="system-images;android-35;google_apis_playstore;x86_64"><uses-license ref="lic"/><channelRef ref="channel-0"/><archives><archive><complete><size>7</size><url>35.zip</url></complete></archive></archives></remotePackage>
<remotePackage path="system-images;android-34;google_apis_playstore;x86_64"><uses-license ref="lic"/><channelRef ref="channel-0"/><archives><archive><complete><size>7</size><url>34.zip</url></complete></archive></archives></remotePackage>
<remotePackage path="system-images;android-38;google_apis_playstore;x86_64"><uses-license ref="lic"/><channelRef ref="channel-3"/><archives><archive><complete><size>7</size><url>38.zip</url></complete></archive></archives></remotePackage>
<remotePackage path="system-images;android-32;google_apis_playstore;x86_64"><uses-license ref="lic"/><channelRef ref="channel-0"/><archives><archive><complete><size>7</size><url>32.zip</url></complete></archive></archives></remotePackage>
<remotePackage path="system-images;android-36-ext18;google_apis_playstore;x86_64"><uses-license ref="lic"/><archives><archive><complete><size>7</size><url>e.zip</url></complete></archive></archives></remotePackage></r>`

func testSDK(t *testing.T) (root string, cat *Catalog) {
	files := map[string][]byte{"/sys-img2-3.xml": []byte(listXML), "/36.zip": imageZip(t, "6.6-good"), "/35.zip": imageZip(t, "6.6-other"),
		"/34.zip": imageZip(t, "6.1-new")}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}))
	t.Cleanup(srv.Close)
	old := RepoURL
	RepoURL = srv.URL + "/"
	t.Cleanup(func() { RepoURL = old })
	root = t.TempDir()
	t.Setenv("ANDROID_SDK_ROOT", root)
	t.Setenv("ANDROID_AVD_HOME", t.TempDir())
	// API 34 is installed with an older kernel than the one Google has now.
	dir := filepath.Join(root, "system-images", "android-34", "google_apis_playstore", "x86_64")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "kernel-ranchu"), bzImage("6.1-good"), 0o644)
	return root, Fetch(context.Background())
}

func TestList(t *testing.T) {
	root, cat := testSDK(t)
	if cat.Err != nil {
		t.Fatal(cat.Err)
	}
	got := cat.List(root, func(k string) bool { return strings.HasSuffix(k, "-good") })
	if len(got) != 2 || got[0].API != "34" || !got[0].Installed || got[1].API != "36" || got[1].Installed || got[1].Size != 7 {
		t.Fatalf("%+v", got)
	}
	// An installed image without a supported kernel is not offered as a download.
	got = cat.List(root, func(k string) bool { return k == "6.1-new" })
	if len(got) != 0 {
		t.Fatalf("an update of an installed image was offered: %+v", got)
	}
}

func TestLicense(t *testing.T) {
	root, cat := testSDK(t)
	l, ok := cat.License("system-images;android-36;google_apis_playstore;x86_64")
	if !ok || l.Text != "Terms one two\n\nend" {
		t.Fatalf("%q", l.Text)
	}
	if l.Accepted(root) {
		t.Fatal("accepted without a license file")
	}
	sum := sha1.Sum([]byte(l.Text))
	os.MkdirAll(filepath.Join(root, "licenses"), 0o755)
	os.WriteFile(filepath.Join(root, "licenses", "lic"), []byte("\n0000\n"+hex.EncodeToString(sum[:])), 0o644)
	if !l.Accepted(root) {
		t.Fatal("not accepted with its hash in the license file")
	}
}

type quiet struct{ io.Writer }

func (quiet) Event(flow.Event)                       {}
func (quiet) WaitUser(context.Context, string) error { return nil }

func TestCreateRefuses(t *testing.T) {
	root, cat := testSDK(t)
	bin := filepath.Join(root, "cmdline-tools", "latest", "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "avdmanager"+scriptExt()), nil, 0o755)
	os.WriteFile(filepath.Join(os.Getenv("ANDROID_AVD_HOME"), "Taken.ini"), nil, 0o644)
	const pkg = "system-images;android-36;google_apis_playstore;x86_64"
	for _, c := range []struct {
		o    CreateOptions
		want string
	}{
		{CreateOptions{Name: `a" & calc`, Package: pkg}, "letters"},
		{CreateOptions{Name: "..", Package: pkg}, "letters"},
		{CreateOptions{Name: "a", Package: "platforms;android-36"}, "unknown system image"},
		{CreateOptions{Name: "taken", Package: pkg}, "already exists"},
		{CreateOptions{Name: "a", Package: pkg}, "license"},
	} {
		err := Create(context.Background(), c.o, cat, quiet{io.Discard})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			if err == ErrNoJava && c.want == "license" {
				t.Skip("no Java here")
			}
			t.Errorf("%+v: %v, want %q", c.o, err, c.want)
		}
	}
}

func TestTail(t *testing.T) {
	var log bytes.Buffer
	var got []int
	w := &tail{log: &log, percent: func(n int) { got = append(got, n) }, shown: -1}
	io.WriteString(w, "[=  ] 10% Downlo")
	io.WriteString(w, "ading\r[=  ] 10% Downloading\r[== ] 55% Unzipping\rdone\r\n")
	if len(got) != 2 || got[0] != 10 || got[1] != 55 || log.String() != "  done\n" {
		t.Fatalf("%v %q", got, log.String())
	}
}

func TestTune(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.ini")
	os.WriteFile(p, []byte("a=1\r\nhw.ramSize=2G\r\nhw.keyboard=no\r\n"), 0o644)
	if err := tune(p, "X"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if s := string(b); !strings.HasPrefix(s, "a=1\n") || strings.Count(s, "hw.ramSize=") != 1 || !strings.Contains(s, "hw.ramSize=4096\n") {
		t.Fatalf("%q", s)
	}
}

func TestWatchDownload(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".sdk", "arch")
	os.MkdirAll(dir, 0o755)
	old := filepath.Join(dir, "old.part")
	os.WriteFile(old, make([]byte, 90), 0o644)
	os.Chtimes(old, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	got := make(chan int, 10)
	go watchDownload(ctx, root, 200, 10*time.Millisecond, func(n int) { got <- n })
	time.Sleep(50 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "new.part"), make([]byte, 50), 0o644)
	select {
	case n := <-got:
		if n != 25 {
			t.Fatalf("got %d%%, want 25%%", n)
		}
	case <-ctx.Done():
		t.Fatal("no progress reported")
	}
}
