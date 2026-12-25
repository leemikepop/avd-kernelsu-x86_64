package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/flow"
)

func newTestServer() (*Server, http.Handler) {
	s := New("test", io.Discard)
	s.addr = "127.0.0.1:43210"
	return s, s.Handler()
}

func do(h http.Handler, method, target, host string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestTokenExchange(t *testing.T) {
	s, h := newTestServer()
	if w := do(h, "GET", "/?t=wrong", s.addr, nil, ""); w.Code != http.StatusForbidden {
		t.Fatalf("wrong token: %d", w.Code)
	}
	w := do(h, "GET", "/?t="+s.Token(), s.addr, nil, "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("token: %d", w.Code)
	}
	c := w.Result().Cookies()
	if len(c) != 1 || c[0].Value != s.Token() || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie: %+v", c)
	}
	if w := do(h, "GET", "/", s.addr, nil, ""); w.Code != http.StatusForbidden {
		t.Fatalf("page without cookie: %d", w.Code)
	}
	w = do(h, "GET", "/", s.addr, map[string]string{"Cookie": cookieName + "=" + s.Token()}, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "avd-ksu") {
		t.Fatalf("page with cookie: %d", w.Code)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("CSP %q", csp)
	}
}

func TestGuard(t *testing.T) {
	s, h := newTestServer()
	ck := cookieName + "=" + s.Token()
	ctype := "application/json"
	cases := []struct {
		name   string
		method string
		host   string
		hdr    map[string]string
		want   int
	}{
		{"ok", "GET", s.addr, map[string]string{"Cookie": ck}, http.StatusOK},
		{"localhost ok", "GET", "localhost:43210", map[string]string{"Cookie": ck}, http.StatusOK},
		{"no cookie", "GET", s.addr, nil, http.StatusForbidden},
		{"rebinding host", "GET", "evil.example:43210", map[string]string{"Cookie": ck}, http.StatusForbidden},
		{"foreign origin", "POST", s.addr, map[string]string{"Cookie": ck, "Origin": "http://evil.example", "Content-Type": ctype}, http.StatusForbidden},
		{"form post", "POST", s.addr, map[string]string{"Cookie": ck, "Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"same origin post", "POST", s.addr, map[string]string{"Cookie": ck, "Origin": "http://" + s.addr, "Content-Type": ctype}, http.StatusOK},
	}
	for _, c := range cases {
		path := "/api/info"
		if c.method == "POST" {
			path = "/api/cancel"
		}
		if w := do(h, c.method, path, c.host, c.hdr, "{}"); w.Code != c.want {
			t.Errorf("%s: got %d, want %d (%s)", c.name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
		}
	}
}

func TestEventsIdle(t *testing.T) {
	s, h := newTestServer()
	w := do(h, "GET", "/api/events", s.addr, map[string]string{"Cookie": cookieName + "=" + s.Token()}, "")
	if !strings.Contains(w.Body.String(), "event: idle") {
		t.Fatalf("got %q", w.Body.String())
	}
}

func TestJobLogLines(t *testing.T) {
	j := newJob(flowOptions())
	j.Write([]byte("a\r\nb"))
	j.Write([]byte("c\nd\n"))
	var lines []string
	for _, m := range j.msgs {
		lines = append(lines, m.Line)
	}
	if strings.Join(lines, "|") != "a|bc|d" {
		t.Fatalf("lines %q", lines)
	}
}

func flowOptions() flow.Options { return flow.Options{AVD: "x"} }

// Every translation has exactly the texts of en.json, with the same placeholders, and the page only
// uses texts that exist.
func TestTranslations(t *testing.T) {
	load := func(code string) map[string]string {
		b, err := static.ReadFile("static/i18n/" + code + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		return m
	}
	en := load("en")
	langs := languages()
	if len(langs) < 2 || langs[0].Code != "en" {
		t.Fatalf("languages %+v", langs)
	}
	holes := regexp.MustCompile(`\{\d\}`)
	for _, l := range langs {
		m := load(l.Code)
		for k, v := range en {
			if m[k] == "" {
				t.Errorf("%s: %q is missing", l.Code, k)
			}
			if a, b := holes.FindAllString(v, -1), holes.FindAllString(m[k], -1); len(a) != len(b) {
				t.Errorf("%s: %q has placeholders %v, want %v", l.Code, k, b, a)
			}
		}
		for k := range m {
			if _, ok := en[k]; !ok {
				t.Errorf("%s: %q is not in en.json", l.Code, k)
			}
		}
	}
	html, _ := static.ReadFile("static/index.html")
	js, _ := static.ReadFile("static/app.js")
	for _, m := range regexp.MustCompile(`data-i18n="(\w+)"|\bt\("(\w+)"[,)]`).FindAllStringSubmatch(string(html)+string(js), -1) {
		if k := m[1] + m[2]; en[k] == "" {
			t.Errorf("the page uses %q, which is not in en.json", k)
		}
	}
}
