package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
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
	json := "application/json"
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
		{"foreign origin", "POST", s.addr, map[string]string{"Cookie": ck, "Origin": "http://evil.example", "Content-Type": json}, http.StatusForbidden},
		{"form post", "POST", s.addr, map[string]string{"Cookie": ck, "Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"same origin post", "POST", s.addr, map[string]string{"Cookie": ck, "Origin": "http://" + s.addr, "Content-Type": json}, http.StatusOK},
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
