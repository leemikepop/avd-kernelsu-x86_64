// Package webui serves the graphical interface: a local web page on 127.0.0.1, opened in the
// user's browser, that drives the same code as the CLI.
package webui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/avdmgr"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/device"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/flow"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/patch"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/release"
	"github.com/leemikepop/avd-kernelsu-x86_64/internal/sdk"
)

//go:embed static
var static embed.FS

const cookieName = "avd_ksu"

// Server is the web UI.
type Server struct {
	Version   string
	AssetsDir string // hidden --assets-dir, passed to setups
	Log       io.Writer

	token string
	addr  string // 127.0.0.1:port
	quit  chan struct{}

	mu  sync.Mutex
	job *job

	imagesMu sync.Mutex
	images   *avdmgr.Catalog

	cacheMu sync.Mutex
	assets  map[string]cachedAssets // "<variant> <version>"
}

type cachedAssets struct {
	as   *release.Assets
	when time.Time
}

const cacheFor = 10 * time.Minute

// openAssets is release.Open with a short cache, so SHA256SUMS is not fetched for every request.
func (s *Server) openAssets(variant, version string) (*release.Assets, error) {
	key := variant + " " + version
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if c, ok := s.assets[key]; ok && time.Since(c.when) < cacheFor {
		return c.as, nil
	}
	as, err := release.Open(variant, version, s.AssetsDir, s.Log)
	if err != nil {
		return nil, err
	}
	if s.assets == nil {
		s.assets = map[string]cachedAssets{}
	}
	s.assets[key] = cachedAssets{as, time.Now()}
	return as, nil
}

// New makes a server with a fresh random token.
func New(version string, log io.Writer) *Server {
	b := make([]byte, 24)
	rand.Read(b)
	return &Server{Version: version, Log: log, token: hex.EncodeToString(b), quit: make(chan struct{})}
}

// Run listens on a random 127.0.0.1 port, opens the browser (unless noBrowser), and serves until
// ctx ends or the page asks to quit.
func (s *Server) Run(ctx context.Context, noBrowser bool) error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	s.addr = l.Addr().String()
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	url := fmt.Sprintf("http://%s/?t=%s", s.addr, s.token)
	fmt.Fprintf(s.Log, "avd-ksu %s is running at\n  %s\nKeep this window open while you use it; close it (or press Ctrl+C) to quit.\n", s.Version, url)
	if !noBrowser {
		if err := openBrowser(url); err != nil {
			fmt.Fprintf(s.Log, "could not open a browser (%v): open the address above yourself\n", err)
		}
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(l) }()
	select {
	case <-ctx.Done():
	case <-s.quit:
	case err := <-errc:
		return err
	}
	s.mu.Lock()
	if s.job != nil {
		s.job.cancel()
	}
	s.mu.Unlock()
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

// Addr is the listening address (after Run started).
func (s *Server) Addr() string { return s.addr }

// Token is the secret the page must present.
func (s *Server) Token() string { return s.token }

func openBrowser(url string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	return c.Start()
}

// Handler is the HTTP handler with the access checks in front.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, "static")
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		// The first visit carries ?t=<token>: trade it for a cookie and drop it from the address bar.
		if t := r.URL.Query().Get("t"); t != "" {
			if !s.tokenOK(t) {
				http.Error(w, "wrong token: use the address printed in the avd-ksu window", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !s.cookieOK(r) {
			http.Error(w, "open the address printed in the avd-ksu window", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /api/info", s.apiInfo)
	mux.HandleFunc("GET /api/avds", s.apiAVDs)
	mux.HandleFunc("GET /api/versions", s.apiVersions)
	mux.HandleFunc("GET /api/events", s.apiEvents)
	mux.HandleFunc("GET /api/images", s.apiImages)
	mux.HandleFunc("POST /api/create", s.apiCreate)
	mux.HandleFunc("POST /api/setup", s.apiSetup)
	mux.HandleFunc("POST /api/cancel", s.apiCancel)
	mux.HandleFunc("POST /api/start", s.apiStart)
	mux.HandleFunc("POST /api/restore", s.apiRestore)
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true})
		go func() { time.Sleep(200 * time.Millisecond); close(s.quit) }()
	})
	return s.guard(mux)
}

func (s *Server) tokenOK(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

func (s *Server) cookieOK(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && s.tokenOK(c.Value)
}

// guard rejects requests that did not come from our own page: a wrong Host (DNS rebinding), a
// foreign Origin, a missing cookie, or a POST without a JSON body type (cross-site forms).
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if s.addr != "" && host != s.addr && host != strings.Replace(s.addr, "127.0.0.1", "localhost", 1) {
			http.Error(w, "bad host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+host {
			http.Error(w, "bad origin", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if !s.cookieOK(r) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "JSON only", http.StatusUnsupportedMediaType)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(v)
}

func (s *Server) apiInfo(w http.ResponseWriter, r *http.Request) {
	root, err := sdk.Root()
	busy, kind := "", "" // the AVD being set up or created
	if j := s.currentJob(); j != nil && !j.finished() {
		busy, kind = j.avd, j.kind
	}
	info := map[string]any{"version": s.Version, "variants": s.variants(), "languages": languages(),
		"sdk": root, "data": flow.DataDir(), "busy": busy, "busy_kind": kind}
	if err != nil {
		info["sdk_error"] = err.Error()
	}
	writeJSON(w, info)
}

// variants are the ones that can be installed: with --assets-dir only those in that directory.
func (s *Server) variants() []string {
	if s.AssetsDir == "" {
		return release.Variants
	}
	out := []string{}
	for _, v := range release.Variants {
		if _, err := s.openAssets(v, ""); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// Language is one static/i18n/<code>.json.
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// languages lists the translations, English (the fallback) first.
func languages() []Language {
	files, _ := fs.Glob(static, "static/i18n/*.json")
	out := []Language{}
	for _, f := range files {
		b, _ := static.ReadFile(f)
		var m map[string]string
		if json.Unmarshal(b, &m) == nil {
			out = append(out, Language{strings.TrimSuffix(path.Base(f), ".json"), m["_name"]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Code == "en" && out[j].Code != "en" })
	return out
}

var apiRe = regexp.MustCompile(`android-([0-9.]+)`)

// AVDInfo is one emulator in the list.
type AVDInfo struct {
	Name    string      `json:"name"`
	API     string      `json:"api"`
	Image   string      `json:"image"`
	Kernel  string      `json:"kernel"`
	Page16K bool        `json:"page16k"`
	Ramdisk string      `json:"ramdisk"` // the SDK ramdisk's state
	Target  string      `json:"target"`  // supported target for the chosen variant/version, "" if none
	Running string      `json:"running"` // adb serial when running
	Setup   *flow.Setup `json:"setup"`   // recorded by an earlier setup
	Error   string      `json:"error,omitempty"`
	Launch  string      `json:"launch,omitempty"`
	InPlace bool        `json:"in_place"`
}

func (s *Server) apiAVDs(w http.ResponseWriter, r *http.Request) {
	avds, err := sdk.ListAVDs()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var targets *patch.Targets
	var relErr string // why Target is unknown: the release could not be read
	if v := r.URL.Query().Get("variant"); v != "" {
		as, err := s.openAssets(v, r.URL.Query().Get("version"))
		if err == nil {
			targets, err = patch.LoadTargets(as)
		}
		if err != nil {
			relErr = err.Error()
		}
	}
	running := map[string]string{}
	for serial, name := range device.RunningAVDs() {
		running[name] = serial
	}
	state := flow.LoadState()
	out := []AVDInfo{}
	for _, a := range avds {
		in := AVDInfo{Name: a.Name, Running: running[a.Name]}
		if st, ok := state[a.Name]; ok {
			st := st
			in.Setup = &st
			if st.Ramdisk != "" {
				in.Launch = device.LaunchCommand(a.Name, st.Ramdisk)
			}
		}
		img, err := a.ImageDir()
		if err != nil {
			in.Error = err.Error()
			out = append(out, in)
			continue
		}
		in.Image = img
		if m := apiRe.FindStringSubmatch(filepath.ToSlash(img)); m != nil {
			in.API = m[1]
		}
		in.Page16K = sdk.PageSize16K(img)
		in.Ramdisk = patch.RamdiskState(img)
		in.InPlace = patch.InPlace(img)
		if in.Kernel, err = sdk.KernelRelease(filepath.Join(img, "kernel-ranchu")); err != nil {
			in.Error = err.Error()
		} else if targets != nil {
			if t, err := targets.Match(in.Kernel); err == nil {
				in.Target = t.ID
			}
		}
		out = append(out, in)
	}
	writeJSON(w, map[string]any{"avds": out, "release_error": relErr})
}

func (s *Server) apiVersions(w http.ResponseWriter, r *http.Request) {
	variant := r.URL.Query().Get("variant")
	type ver struct {
		Version    string `json:"version"`
		Prerelease bool   `json:"prerelease"`
		URL        string `json:"url"`
	}
	out := []ver{}
	if s.AssetsDir != "" {
		if as, err := s.openAssets(variant, ""); err == nil {
			out = append(out, ver{Version: as.Version})
		}
		writeJSON(w, out)
		return
	}
	rels, err := release.List(variant)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	for _, r := range rels {
		out = append(out, ver{r.Version(variant), r.Prerelease, r.HTMLURL})
	}
	writeJSON(w, out)
}

type avdReq struct {
	AVD string `json:"avd"`
}

func (s *Server) apiSetup(w http.ResponseWriter, r *http.Request) {
	var o flow.Options
	if err := readJSON(r, &o); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	o.AssetsDir = s.AssetsDir
	if a, err := sdk.FindAVD(o.AVD); err == nil {
		if img, err := a.ImageDir(); err == nil {
			o.AllowShell = flow.NeedsShell(o.Variant, sdk.PageSize16K(img))
		}
	}
	s.startJob(w, newJob(o.AVD, "root", setup(o)))
}

func (s *Server) startJob(w http.ResponseWriter, j *job) {
	s.mu.Lock()
	if s.job != nil && !s.job.finished() {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, errors.New("a setup is already running"))
		return
	}
	s.job = j
	s.mu.Unlock()
	go j.run(s.Log)
	writeJSON(w, map[string]bool{"ok": true})
}

// catalog is Google's image list, read once per run (again after a failure).
func (s *Server) catalog(ctx context.Context) *avdmgr.Catalog {
	s.imagesMu.Lock()
	defer s.imagesMu.Unlock()
	if s.images == nil || s.images.Err != nil {
		s.images = avdmgr.Fetch(ctx)
	}
	return s.images
}

// apiImages lists the system images a new AVD can use. The license is only sent while the SDK does
// not have it accepted.
func (s *Server) apiImages(w http.ResponseWriter, r *http.Request) {
	root, err := sdk.Root()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	switch err := avdmgr.Check(root); {
	case errors.Is(err, avdmgr.ErrNoTools):
		writeJSON(w, map[string]any{"problem": "noTools"})
		return
	case err != nil:
		writeJSON(w, map[string]any{"problem": "noJava"})
		return
	}
	as, err := s.openAssets(r.URL.Query().Get("variant"), "")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	ts, err := patch.LoadTargets(as)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	cat := s.catalog(context.WithoutCancel(r.Context()))
	type image struct {
		avdmgr.Image
		License string `json:"license,omitempty"`
	}
	images, licenses := []image{}, map[string]string{}
	for _, im := range cat.List(root, func(k string) bool { _, err := ts.Match(k); return err == nil }) {
		out := image{Image: im}
		if !im.Installed {
			if l, ok := cat.License(im.Package); ok && !l.Accepted(root) {
				out.License = l.ID
				licenses[l.ID] = l.Text
			}
		}
		images = append(images, out)
	}
	msg := ""
	if cat.Err != nil {
		msg = cat.Err.Error()
	}
	writeJSON(w, map[string]any{"images": images, "licenses": licenses, "error": msg})
}

func (s *Server) apiCreate(w http.ResponseWriter, r *http.Request) {
	var o avdmgr.CreateOptions
	if err := readJSON(r, &o); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cat := s.catalog(context.WithoutCancel(r.Context()))
	s.startJob(w, newJob(o.Name, "create", func(ctx context.Context, ui flow.UI) error { return avdmgr.Create(ctx, o, cat, ui) }))
}

func (s *Server) currentJob() *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job
}

func (s *Server) apiCancel(w http.ResponseWriter, r *http.Request) {
	if j := s.currentJob(); j != nil {
		j.cancel()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiStart(w http.ResponseWriter, r *http.Request) {
	var q avdReq
	if err := readJSON(r, &q); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if j := s.currentJob(); j != nil && !j.finished() {
		writeErr(w, http.StatusConflict, errors.New("a setup is running"))
		return
	}
	for _, name := range device.RunningAVDs() {
		if name == q.AVD {
			writeErr(w, http.StatusConflict, fmt.Errorf("%s is already running", q.AVD))
			return
		}
	}
	e, err := flow.Start(q.AVD)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "port": e.Port,
		"log": fmt.Sprintf("$ %s\n  started %s on port %d (its output: %s)", e.CmdLine, q.AVD, e.Port, flow.EmulatorLog(q.AVD))})
}

// apiRestore undoes a setup: puts back the stock SDK ramdisk (in-place setups) and forgets
// our patched ramdisk file. Root data stays on the AVD until a wipe.
func (s *Server) apiRestore(w http.ResponseWriter, r *http.Request) {
	var q avdReq
	if err := readJSON(r, &q); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a, err := sdk.FindAVD(q.AVD)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	img, err := a.ImageDir()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	logl := []string{"# restore " + q.AVD}
	if patch.InPlace(img) {
		if err := patch.Restore(img); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		logl = append(logl, "# copied "+filepath.Join(img, "ramdisk.img"+patch.StockSuffix)+" back to ramdisk.img")
	}
	if st, ok := flow.LoadState()[q.AVD]; ok {
		if st.Ramdisk != "" && strings.HasPrefix(st.Ramdisk, flow.DataDir()) {
			removeQuiet(st.Ramdisk)
			logl = append(logl, "# deleted "+st.Ramdisk)
		}
		flow.SaveSetup(q.AVD, nil)
	}
	writeJSON(w, map[string]string{"log": strings.Join(logl, "\n")})
}
