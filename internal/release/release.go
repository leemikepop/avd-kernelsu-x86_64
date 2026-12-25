// Package release finds this project's GitHub releases and downloads their assets into a
// local cache, checked against the release's SHA256SUMS.
package release

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Variants are the builds a release can carry, as in .github/avd-targets.json.
var Variants = []string{"kernelsu", "kernelsu-next", "kernelsu-next-susfs"}

// SusfsVariant is the preview: the KernelSU-Next fork plus the SUSFS guard LKM.
const SusfsVariant = "kernelsu-next-susfs"

// short names the variants in asset file names (release tags keep the full name).
var short = map[string]string{"kernelsu": "ksu", "kernelsu-next": "ksun", SusfsVariant: "ksun-sus"}

var (
	// Repo is owner/name of the repository whose releases are used.
	Repo = envOr("AVD_KSU_REPO", "leemikepop/avd-kernelsu-x86_64")
	// APIBase is the GitHub API root (replaced in tests).
	APIBase = "https://api.github.com"
	// Client is used for every request.
	Client = &http.Client{Timeout: 10 * time.Minute}
)

// CacheDir is where downloaded assets are kept: $AVD_KSU_CACHE or ~/.cache/avd-ksu. Keep it short:
// long paths hit MAX_PATH on Windows.
func CacheDir() string {
	if v := os.Getenv("AVD_KSU_CACHE"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "avd-ksu")
}

// Release is the part of a GitHub release this tool reads.
type Release struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	HTMLURL    string `json:"html_url"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func get(url string, api bool) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "avd-ksu")
	if api {
		req.Header.Set("Accept", "application/vnd.github+json")
		if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	resp, err := Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

var versionSplit = regexp.MustCompile(`[.\-]`)

// VersionKey turns "v3.4.2-111-g4d58e755" into [3 4 2 111 -1]: non-numeric parts sort first.
func VersionKey(ver string) []int {
	var key []int
	for _, p := range versionSplit.Split(strings.TrimLeft(ver, "v"), -1) {
		n, err := strconv.Atoi(p)
		if err != nil || p == "" || strings.ContainsAny(p, "+-") {
			n = -1
		}
		key = append(key, n)
	}
	return key
}

// compareKeys orders version keys like Python tuples.
func compareKeys(a, b []int) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return len(a) - len(b)
}

// all is the repository's release list, kept for a while: every variant comes from the same list,
// and the GitHub API allows only 60 requests an hour without a token.
var all struct {
	sync.Mutex
	from string
	when time.Time
	rels []*Release
}

const listFor = 10 * time.Minute

func fetchAll() ([]*Release, error) {
	all.Lock()
	defer all.Unlock()
	from := APIBase + "/" + Repo
	if all.from == from && time.Since(all.when) < listFor {
		return all.rels, nil
	}
	var out []*Release
	for page := 1; page <= 10; page++ {
		resp, err := get(fmt.Sprintf("%s/repos/%s/releases?per_page=100&page=%d", APIBase, Repo, page), true)
		if err != nil {
			return nil, err
		}
		var rels []*Release
		err = json.NewDecoder(resp.Body).Decode(&rels)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("release list: %w", err)
		}
		out = append(out, rels...)
		if len(rels) < 100 {
			break
		}
	}
	all.from, all.when, all.rels = from, time.Now(), out
	return out, nil
}

// List returns the releases of variant, newest version first (drafts left out).
func List(variant string) ([]*Release, error) {
	rels, err := fetchAll()
	if err != nil {
		return nil, err
	}
	var out []*Release
	for _, r := range rels {
		// "kernelsu-" must not match "kernelsu-next-...": the version starts with v.
		if !r.Draft && strings.HasPrefix(r.TagName, variant+"-v") {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return compareKeys(VersionKey(out[i].Version(variant)), VersionKey(out[j].Version(variant))) > 0
	})
	return out, nil
}

// Version is the tag without the "<variant>-" prefix.
func (r *Release) Version(variant string) string { return strings.TrimPrefix(r.TagName, variant+"-") }

// Find returns the release of variant for an exact version, or with version "" the highest
// non-prerelease version (the highest prerelease when the variant has only prereleases, as the
// kernelsu-next-susfs preview does).
func Find(variant, version string) (*Release, error) {
	rels, err := List(variant)
	if err != nil {
		return nil, err
	}
	var latestPre *Release
	for _, r := range rels {
		switch {
		case version != "":
			if r.Version(variant) == version {
				return r, nil
			}
		case !r.Prerelease:
			return r, nil
		case latestPre == nil:
			latestPre = r
		}
	}
	if version == "" && latestPre != nil {
		return latestPre, nil
	}
	v := version
	if v == "" {
		v = "(latest)"
	}
	return nil, fmt.Errorf("no release for %s %s in %s", variant, v, Repo)
}

// Assets are the files of one release, from GitHub (cached) or from a local directory.
type Assets struct {
	Variant string
	Version string
	Tag     string // the release tag, "" for a local directory
	URL     string // the release page
	local   string
	files   map[string]string // name -> download URL or local path
	sums    map[string]string // name -> sha256 from SHA256SUMS
	log     io.Writer
}

// Open finds the release (or reads localDir, the hidden --assets-dir) and its SHA256SUMS.
func Open(variant, version, localDir string, log io.Writer) (*Assets, error) {
	if log == nil {
		log = io.Discard
	}
	a := &Assets{Variant: variant, files: map[string]string{}, sums: map[string]string{}, log: log}
	if localDir != "" {
		// Absolute: exec refuses to run a program found only as a bare name in the current directory.
		localDir, err := filepath.Abs(localDir)
		if err != nil {
			return nil, err
		}
		a.local = localDir
		ents, err := os.ReadDir(localDir)
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			a.files[e.Name()] = filepath.Join(localDir, e.Name())
		}
		a.Version = version
		if a.Version == "" {
			if a.Version = a.guessVersion(); a.Version == "" {
				return nil, errors.New("cannot determine version from --assets-dir; pass --version")
			}
		}
	} else {
		rel, err := Find(variant, version)
		if err != nil {
			return nil, err
		}
		a.Version = rel.TagName[len(variant)+1:]
		a.Tag, a.URL = rel.TagName, rel.HTMLURL
		for _, f := range rel.Assets {
			a.files[f.Name] = f.URL
		}
		fmt.Fprintf(log, "release: %s  (%s)\n", rel.TagName, rel.HTMLURL)
	}
	if a.Has("SHA256SUMS") {
		// Always fetched fresh: a release re-published with --clobber changes it.
		p, err := a.get("SHA256SUMS", true)
		if err != nil {
			return nil, err
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) == 2 {
				a.sums[strings.TrimPrefix(fs[1], "*")] = fs[0]
			}
		}
	}
	return a, nil
}

// guessVersion reads the version from a host ksud name: ksud-<variant>-<version>-<triple>.
func (a *Assets) guessVersion() string {
	for name := range a.files {
		for _, v := range []string{short[a.Variant], a.Variant} {
			rest, ok := strings.CutPrefix(name, "ksud-"+v+"-")
			if !ok || !strings.HasPrefix(rest, "v") {
				continue
			}
			for _, arch := range []string{"-x86_64-", "-aarch64-"} {
				if i := strings.Index(rest, arch); i > 0 {
					return rest[:i]
				}
			}
		}
	}
	return ""
}

// Name fills the {} of an asset name pattern with "<variant>-<version>": the short variant name
// (ksun-v3.4.2), or the full one when the release still uses it (kernelsu-next-v3.4.2, up to 2026-12).
func (a *Assets) Name(pattern string) string {
	if n := strings.Replace(pattern, "{}", a.Variant+"-"+a.Version, 1); a.Has(n) {
		return n
	}
	return strings.Replace(pattern, "{}", short[a.Variant]+"-"+a.Version, 1)
}

// Has reports whether the release has an asset with this name.
func (a *Assets) Has(name string) bool { _, ok := a.files[name]; return ok }

// Names returns the asset names, sorted.
func (a *Assets) Names() []string {
	var ns []string
	for n := range a.files {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return ns
}

// Match returns the first asset name matching the pattern (filepath.Match syntax), or "".
func (a *Assets) Match(pattern string) string {
	for _, n := range a.Names() {
		if ok, _ := filepath.Match(pattern, n); ok {
			return n
		}
	}
	return ""
}

// Get returns a local path of the asset, downloading it into the cache when needed.
func (a *Assets) Get(name string) (string, error) { return a.get(name, false) }

func (a *Assets) get(name string, fresh bool) (string, error) {
	src, ok := a.files[name]
	if !ok {
		return "", fmt.Errorf("asset %s not in release (available: %s)", name, strings.Join(a.Names(), ", "))
	}
	if a.local != "" {
		if !a.hashOK(name, src) {
			return "", fmt.Errorf("sha256 mismatch for %s", name)
		}
		return src, nil
	}
	path := filepath.Join(CacheDir(), a.Variant, a.Version, name)
	_, statErr := os.Stat(path)
	downloaded := fresh || statErr != nil
	if downloaded {
		if err := a.download(name, src, path); err != nil {
			return "", err
		}
	}
	if !a.hashOK(name, path) && !downloaded {
		// Cached copy from an earlier publish of this release: fetch it again once.
		if err := a.download(name, src, path); err != nil {
			return "", err
		}
	}
	if !a.hashOK(name, path) {
		os.Remove(path)
		return "", fmt.Errorf("sha256 mismatch for %s", name)
	}
	return path, nil
}

func (a *Assets) download(name, url, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	fmt.Fprintf(a.log, "download %s\n", name)
	resp, err := get(url, false)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	tmp := path + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("download %s: %w", name, err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (a *Assets) hashOK(name, path string) bool {
	want, ok := a.sums[name]
	if !ok {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == want
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
