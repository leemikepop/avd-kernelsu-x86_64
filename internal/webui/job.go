package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/flow"
)

// message is one server-sent event: a step event, a log line, a wait prompt, or the end.
type message struct {
	Kind  string      `json:"kind"` // event | log | end
	Event *flow.Event `json:"event,omitempty"`
	Line  string      `json:"line,omitempty"`
	Error string      `json:"error,omitempty"`
}

// job is one setup run. It keeps every message, so a page that reconnects sees the whole run.
type job struct {
	opts   flow.Options
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	msgs    []message
	notify  chan struct{} // closed and replaced on every new message
	done    bool
	partial string // log text after the last newline
	resumeC chan struct{}
}

func newJob(o flow.Options) *job {
	ctx, cancel := context.WithCancel(context.Background())
	return &job{opts: o, ctx: ctx, cancel: cancel, notify: make(chan struct{})}
}

func (j *job) add(m message) {
	j.mu.Lock()
	j.msgs = append(j.msgs, m)
	close(j.notify)
	j.notify = make(chan struct{})
	j.mu.Unlock()
}

func (j *job) finished() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.done
}

// Event implements flow.UI.
func (j *job) Event(e flow.Event) { j.add(message{Kind: "event", Event: &e}) }

// Write implements flow.UI: whole lines become log messages.
func (j *job) Write(p []byte) (int, error) {
	j.mu.Lock()
	text := j.partial + strings.ReplaceAll(string(p), "\r", "")
	lines := strings.Split(text, "\n")
	j.partial = lines[len(lines)-1]
	j.mu.Unlock()
	for _, l := range lines[:len(lines)-1] {
		j.add(message{Kind: "log", Line: l})
	}
	return len(p), nil
}

// WaitUser implements flow.UI: the page shows a Continue button (the Waiting event came first).
func (j *job) WaitUser(ctx context.Context, msg string) error {
	j.mu.Lock()
	j.resumeC = make(chan struct{})
	c := j.resumeC
	j.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c:
		return nil
	}
}

func (j *job) resume() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.resumeC != nil {
		close(j.resumeC)
		j.resumeC = nil
	}
}

func (j *job) run(console io.Writer) {
	ui := &teeUI{job: j, console: console}
	var err error
	p, err := flow.Prepare(j.opts, ui)
	if err == nil {
		err = flow.Run(j.ctx, p, ui)
	} else {
		j.Event(flow.Event{Step: "prepare", Status: flow.Failed, Message: err.Error()})
	}
	j.mu.Lock()
	rest := j.partial
	j.mu.Unlock()
	if rest != "" {
		j.Write([]byte("\n"))
	}
	m := message{Kind: "end"}
	if err != nil {
		m.Error = err.Error()
		if j.ctx.Err() != nil {
			m.Error = "stopped"
		}
	}
	j.mu.Lock()
	j.done = true
	j.mu.Unlock()
	j.add(m)
}

// teeUI also copies everything to the console window.
type teeUI struct {
	job     *job
	console io.Writer
}

func (t *teeUI) Write(p []byte) (int, error) {
	if t.console != nil {
		t.console.Write(p)
	}
	return t.job.Write(p)
}

func (t *teeUI) Event(e flow.Event) {
	if t.console != nil && e.Status != flow.Done {
		fmt.Fprintf(t.console, "[%s] %s\n", e.Status, e.Message)
	}
	t.job.Event(e)
}

func (t *teeUI) WaitUser(ctx context.Context, msg string) error { return t.job.WaitUser(ctx, msg) }

// apiEvents streams the current job's messages as server-sent events, from the start.
func (s *Server) apiEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	j := s.currentJob()
	if j == nil {
		fmt.Fprint(w, "event: idle\ndata: {}\n\n")
		fl.Flush()
		return
	}
	sent := 0
	for {
		j.mu.Lock()
		msgs := j.msgs[sent:]
		wait := j.notify
		j.mu.Unlock()
		for _, m := range msgs {
			b, _ := json.Marshal(m)
			fmt.Fprintf(w, "data: %s\n\n", b)
			sent++
			if m.Kind == "end" {
				fl.Flush()
				return
			}
		}
		fl.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-wait:
		}
	}
}

func removeQuiet(p string) { os.Remove(p) }
