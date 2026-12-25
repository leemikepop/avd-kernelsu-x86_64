// Package avdmgr creates AVDs: it lists the Google Play x86_64 system images whose kernel has a
// build, and runs the SDK's sdkmanager and avdmanager to download an image and create the AVD.
package avdmgr

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/sdk"
)

// RepoURL is Google's Play Store system image repository (replaced in tests).
var RepoURL = "https://dl.google.com/android/repository/sys-img/google_apis_playstore/"

var client = &http.Client{Timeout: 60 * time.Second}

// Image is one system image an AVD can be created from.
type Image struct {
	Package   string `json:"package"` // sdkmanager name: system-images;android-36;google_apis_playstore;x86_64
	API       string `json:"api"`     // 36, 36.1
	Page16K   bool   `json:"page16k"`
	Installed bool   `json:"installed"`
	Size      int64  `json:"size"` // download size in bytes
	Kernel    string `json:"-"`
	license   string
}

// License is an SDK license the user has to accept before a download.
type License struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Accepted reports whether this text is already accepted in the SDK (licenses/<id> lists the SHA-1
// of every accepted version), as Android Studio and sdkmanager record it.
func (l License) Accepted(root string) bool {
	b, _ := os.ReadFile(filepath.Join(root, "licenses", l.ID))
	sum := sha1.Sum([]byte(l.Text))
	return strings.Contains(string(b), hex.EncodeToString(sum[:]))
}

var (
	indent  = regexp.MustCompile(`(\s)[ \t]+`)
	oneLine = regexp.MustCompile(`([^\n])\n([^\n])`)
)

// normalize unwraps the license's paragraphs the way the SDK tools do before hashing it.
func normalize(s string) string {
	s = indent.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "$1")
	for t := ""; t != s; { // twice for one-character lines, whose neighbours overlap
		t, s = s, oneLine.ReplaceAllString(s, "$1 $2")
	}
	return strings.TrimSpace(s)
}

type repo struct {
	Licenses []struct {
		ID   string `xml:"id,attr"`
		Text string `xml:",chardata"`
	} `xml:"license"`
	Packages []struct {
		Path    string `xml:"path,attr"`
		License struct {
			Ref string `xml:"ref,attr"`
		} `xml:"uses-license"`
		Channel struct {
			Ref string `xml:"ref,attr"`
		} `xml:"channelRef"`
		Archives []struct {
			Size int64  `xml:"complete>size"`
			URL  string `xml:"complete>url"`
		} `xml:"archives>archive"`
	} `xml:"remotePackage"`
}

// Stable phone images only: no -extNN, previews, tablet or automotive.
var packageRe = regexp.MustCompile(`^system-images;android-(\d+(?:\.\d+)?);google_apis_playstore(_ps16k)?;x86_64$`)

// Catalog is Google's image list with the kernels read so far.
type Catalog struct {
	images   []Image
	licenses map[string]License
	Err      error // why the downloadable images are missing
}

// size is the download size of a package, 0 if unknown.
func (c *Catalog) size(pkg string) int64 {
	for _, im := range c.images {
		if im.Package == pkg {
			return im.Size
		}
	}
	return 0
}

// License returns the license of a downloadable package.
func (c *Catalog) License(pkg string) (License, bool) {
	for _, im := range c.images {
		if im.Package == pkg {
			l, ok := c.licenses[im.license]
			return l, ok
		}
	}
	return License{}, false
}

// Fetch reads Google's list and, with HTTP range requests, the kernel release inside each image zip
// that is not installed.
func Fetch(ctx context.Context) *Catalog {
	c := &Catalog{licenses: map[string]License{}}
	b, err := httpGet(ctx, RepoURL+"sys-img2-3.xml", "")
	if err != nil {
		c.Err = err
		return c
	}
	var r repo
	if err := xml.Unmarshal(b, &r); err != nil {
		c.Err = fmt.Errorf("system image list: %w", err)
		return c
	}
	for _, l := range r.Licenses {
		c.licenses[l.ID] = License{l.ID, normalize(l.Text)}
	}
	root, _ := sdk.Root()
	var wg sync.WaitGroup
	seen := map[string]bool{}
	urls := []string{}
	for _, p := range r.Packages {
		m := packageRe.FindStringSubmatch(p.Path)
		// channel-0 is stable; older kernels than Android 13's are not supported at all.
		if m == nil || seen[p.Path] || len(p.Archives) == 0 || m[1] < "33" || p.Channel.Ref != "" && p.Channel.Ref != "channel-0" {
			continue
		}
		seen[p.Path] = true
		c.images = append(c.images, Image{Package: p.Path, API: m[1], Page16K: m[2] != "", Size: p.Archives[0].Size, license: p.License.Ref})
		urls = append(urls, p.Archives[0].URL)
	}
	for i := range c.images {
		if sdk.IsDir(packageDir(root, c.images[i].Package)) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			// An image whose kernel cannot be read is left out by List.
			c.images[i].Kernel, _ = remoteKernel(ctx, RepoURL+urls[i])
		}()
	}
	wg.Wait()
	return c
}

func packageDir(root, pkg string) string {
	return filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(pkg, ";", "/")))
}

// List returns the images whose kernel is supported: the installed ones as they are on disk, then
// the downloadable ones, each with 4 KB pages before 16 KB and newest first. An installed image is never offered as a download, since
// updating it would change the AVDs that already use it.
func (c *Catalog) List(root string, supported func(kernel string) bool) []Image {
	var out []Image
	dirs, _ := filepath.Glob(filepath.Join(root, "system-images", "*", "google_apis_playstore*", "x86_64"))
	for _, d := range dirs {
		rel, err := filepath.Rel(root, d)
		if err != nil {
			continue
		}
		pkg := strings.ReplaceAll(filepath.ToSlash(rel), "/", ";")
		m := packageRe.FindStringSubmatch(pkg)
		if m == nil {
			continue
		}
		if k, err := sdk.KernelRelease(filepath.Join(d, "kernel-ranchu")); err == nil && supported(k) {
			out = append(out, Image{Package: pkg, API: m[1], Page16K: m[2] != "", Installed: true, Kernel: k})
		}
	}
	for _, im := range c.images {
		if im.Kernel != "" && supported(im.Kernel) && !sdk.IsDir(packageDir(root, im.Package)) {
			out = append(out, im)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Installed != b.Installed {
			return a.Installed
		}
		if a.Page16K != b.Page16K {
			return b.Page16K
		}
		return a.API > b.API // two digits and an optional minor: text order is number order
	})
	return out
}

func httpGet(ctx context.Context, url, rng string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "avd-ksu")
	want := http.StatusOK
	if rng != "" {
		req.Header.Set("Range", rng)
		want = http.StatusPartialContent
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// remoteFile reads a file over HTTP in blocks, keeping them: a zip's directory and the start of one
// entry need only a few.
type remoteFile struct {
	ctx    context.Context
	url    string
	size   int64
	blocks map[int64][]byte
}

const blockSize = 128 << 10

func (r *remoteFile) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		if off >= r.size {
			return n, io.EOF
		}
		i := off / blockSize
		b, ok := r.blocks[i]
		if !ok {
			end := min((i+1)*blockSize, r.size) - 1
			var err error
			if b, err = httpGet(r.ctx, r.url, fmt.Sprintf("bytes=%d-%d", i*blockSize, end)); err != nil {
				return n, err
			}
			if int64(len(b)) != end-i*blockSize+1 {
				return n, io.ErrUnexpectedEOF
			}
			r.blocks[i] = b
		}
		k := copy(p[n:], b[off-i*blockSize:])
		n, off = n+k, off+int64(k)
	}
	return n, nil
}

// remoteKernel reads the kernel release from the kernel-ranchu inside an image zip.
func remoteKernel(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "HEAD", url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength <= 0 {
		return "", fmt.Errorf("HEAD %s: %s", url, resp.Status)
	}
	z, err := zip.NewReader(&remoteFile{ctx, url, resp.ContentLength, map[int64][]byte{}}, resp.ContentLength)
	if err != nil {
		return "", err
	}
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "/kernel-ranchu") {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			defer rc.Close()
			head, err := io.ReadAll(io.LimitReader(rc, sdk.KernelHead))
			if err != nil {
				return "", err
			}
			return sdk.ParseKernel(bytes.NewReader(head), url)
		}
	}
	return "", fmt.Errorf("%s has no kernel-ranchu", url)
}
