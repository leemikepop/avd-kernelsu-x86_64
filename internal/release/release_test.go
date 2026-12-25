package release

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionKeyOrder(t *testing.T) {
	ordered := []string{"v3.3.0", "v3.3.1", "v3.4.2", "v3.4.2-110-g2eed7e95", "v3.4.2-111-g4d58e755", "v3.10.0"}
	for i := 1; i < len(ordered); i++ {
		if compareKeys(VersionKey(ordered[i-1]), VersionKey(ordered[i])) >= 0 {
			t.Errorf("%s should sort before %s", ordered[i-1], ordered[i])
		}
	}
	if got := VersionKey("v3.4.2-111-g4d58e755"); fmt.Sprint(got) != "[3 4 2 111 -1]" {
		t.Errorf("VersionKey = %v", got)
	}
}

type fakeRel struct {
	Tag string `json:"tag_name"`
	Pre bool   `json:"prerelease"`
	Dr  bool   `json:"draft"`
}

func serveReleases(t *testing.T, rels []fakeRel) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			w.Write([]byte("[]"))
			return
		}
		json.NewEncoder(w).Encode(rels)
	}))
	t.Cleanup(srv.Close)
	old := APIBase
	APIBase = srv.URL
	t.Cleanup(func() { APIBase = old })
}

func TestFind(t *testing.T) {
	serveReleases(t, []fakeRel{
		{Tag: "kernelsu-next-susfs-v3.4.2-110-g2eed7e95", Pre: true},
		{Tag: "kernelsu-next-susfs-v3.4.2-111-g4d58e755", Pre: true},
		{Tag: "kernelsu-next-v3.4.2"},
		{Tag: "kernelsu-next-v3.4.3", Dr: true},
		{Tag: "kernelsu-v3.3.1"},
		{Tag: "kernelsu-v3.4.0-rc1", Pre: true},
		{Tag: "KernelSU-v3.2.0", Pre: true},
	})
	cases := []struct{ variant, version, want string }{
		{"kernelsu", "", "kernelsu-v3.3.1"},                                     // stable wins over a newer prerelease
		{"kernelsu-next", "", "kernelsu-next-v3.4.2"},                           // drafts are skipped
		{"kernelsu-next-susfs", "", "kernelsu-next-susfs-v3.4.2-111-g4d58e755"}, // only prereleases
		{"kernelsu-next-susfs", "v3.4.2-110-g2eed7e95", "kernelsu-next-susfs-v3.4.2-110-g2eed7e95"},
	}
	for _, c := range cases {
		r, err := Find(c.variant, c.version)
		if err != nil || r.TagName != c.want {
			t.Errorf("Find(%s, %q) = %v, %v; want %s", c.variant, c.version, r, err, c.want)
		}
	}
	// "kernelsu-" must not match a "kernelsu-next-..." tag.
	if _, err := Find("kernelsu", "v3.4.2"); err == nil {
		t.Error("kernelsu v3.4.2 must not match kernelsu-next-v3.4.2")
	}
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestAssetsCacheAndHash(t *testing.T) {
	good := []byte("the real ksuinit")
	var hits = map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		switch r.URL.Path {
		case "/SHA256SUMS":
			fmt.Fprintf(w, "%s  ksuinit\n%s *other\n", sum(good), sum([]byte("x")))
		case "/ksuinit":
			w.Write(good)
		case "/bad":
			w.Write([]byte("tampered"))
		}
	}))
	defer srv.Close()
	t.Setenv("AVD_KSU_CACHE", t.TempDir())
	a := &Assets{Variant: "kernelsu", Version: "v1", files: map[string]string{
		"SHA256SUMS": srv.URL + "/SHA256SUMS", "ksuinit": srv.URL + "/ksuinit", "other": srv.URL + "/bad"},
		sums: map[string]string{}, log: os.Stderr}
	p, err := a.get("SHA256SUMS", true)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Fields(line)
		a.sums[strings.TrimPrefix(f[1], "*")] = f[0]
	}
	if a.sums["other"] == "" {
		t.Fatal("a '*name' entry should be read without its star")
	}
	// First Get downloads, second uses the cache.
	for i := 0; i < 2; i++ {
		if _, err := a.Get("ksuinit"); err != nil {
			t.Fatal(err)
		}
	}
	if hits["/ksuinit"] != 1 {
		t.Fatalf("ksuinit downloaded %d times, want 1", hits["/ksuinit"])
	}
	// A cached copy from an earlier publish is fetched again once.
	cached := filepath.Join(CacheDir(), "kernelsu", "v1", "ksuinit")
	os.WriteFile(cached, []byte("stale"), 0o644)
	if _, err := a.Get("ksuinit"); err != nil || hits["/ksuinit"] != 2 {
		t.Fatalf("stale cache: err=%v hits=%d", err, hits["/ksuinit"])
	}
	// A mismatch after download is an error and leaves no file behind.
	if _, err := a.Get("other"); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("want mismatch, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(CacheDir(), "kernelsu", "v1", "other")); err == nil {
		t.Fatal("mismatching download should be removed")
	}
	if _, err := a.Get("missing"); err == nil {
		t.Fatal("unknown asset should fail")
	}
}

func TestLocalAssets(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"ksud-kernelsu-next-susfs-v3.4.2-111-g4d58e755-x86_64-pc-windows-gnu.exe",
		"ksuinit-x86_64-kernelsu-next-susfs-v3.4.2-111-g4d58e755",
	} {
		os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644)
	}
	a, err := Open("kernelsu-next-susfs", "", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Version != "v3.4.2-111-g4d58e755" {
		t.Fatalf("guessed version %q", a.Version)
	}
	if a.Match("ksuinit-*") == "" {
		t.Fatal("Match should find ksuinit")
	}
}

// A bare name such as "ksud.exe" would be looked up in PATH, not run from the assets directory.
func TestLocalAssetsRelativeDir(t *testing.T) {
	dir := t.TempDir()
	name := "ksud-kernelsu-v3.3.2-x86_64-pc-windows-gnu.exe"
	os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	a, err := Open("kernelsu", "", ".", nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.Get(name)
	if err != nil || !filepath.IsAbs(p) {
		t.Fatalf("Get = %q, %v; want an absolute path", p, err)
	}
}

func TestNames(t *testing.T) {
	for _, c := range []struct{ variant, version, file, want string }{
		{"kernelsu", "v3.3.3", "", "ksuinit-x86_64-ksu-v3.3.3"},
		{"kernelsu-next", "v3.5.0", "", "ksuinit-x86_64-ksun-v3.5.0"},
		{SusfsVariant, "v3.5.0-1-gabc", "", "ksuinit-x86_64-ksun-sus-v3.5.0-1-gabc"},
		// Releases up to 2026-12 have the full variant name.
		{"kernelsu-next", "v3.4.2", "ksuinit-x86_64-kernelsu-next-v3.4.2", "ksuinit-x86_64-kernelsu-next-v3.4.2"},
	} {
		a := &Assets{Variant: c.variant, Version: c.version, files: map[string]string{c.file: ""}}
		if got := a.Name("ksuinit-x86_64-{}"); got != c.want {
			t.Errorf("%s: got %s, want %s", c.variant, got, c.want)
		}
	}
}

func TestGuessVersionShortNames(t *testing.T) {
	a := &Assets{Variant: "kernelsu-next", files: map[string]string{"ksud-ksun-sus-v3.5.0-1-gabc-x86_64-pc-windows-gnu.exe": ""}}
	if v := a.guessVersion(); v != "" {
		t.Fatalf("ksun-sus files taken for kernelsu-next %s", v)
	}
	a.Variant = SusfsVariant
	if v := a.guessVersion(); v != "v3.5.0-1-gabc" {
		t.Fatalf("got %q", v)
	}
}
