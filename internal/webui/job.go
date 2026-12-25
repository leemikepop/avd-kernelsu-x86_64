package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/leemikepop/avd-kernelsu-x86_64/internal/flow"
)

// message is one server-sent event: a step event, a log line, or the end.
type message struct {
	Kind  string      `json:"kind"` // event | log | end
	Event *flow.Event `json:"event,omitempty"`
	Line  string      `json:"line,omitempty"`
	Error string      `json:"error,omitempty"`
}

// job is one long run: a setup or a new AVD. It keeps every message, so a page that reconnects sees the whole run.
type job struct {
	avd    string
	kind   string // "root" or "create"
	work   func(ctx context.Context, ui flow.UI) error
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	msgs    []message
	notify  chan struct{} // closed and replaced on every new message
	done    bool
	partial string // log text after the last newline
}

func newJob(avd, kind string, work func(context.Context, flow.UI) error) *job {
	ctx, cancel := context.WithCancel(context.Background())
	return &job{avd: avd, kind: kind, work: work, ctx: ctx, cancel: cancel, notify: make(chan struct{})}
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

func (j *job) run(console io.Writer) {
	ui := &teeUI{job: j, console: console}
	err := j.work(j.ctx, ui)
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

// setup is the work of a "root" job.
func setup(o flow.Options) func(context.Context, flow.UI) error {
	return func(ctx context.Context, ui flow.UI) error {
		p, err := flow.Prepare(o, ui)
		if err != nil {
			ui.Event(flow.Event{Step: "prepare", Status: flow.Failed, Message: err.Error()})
			return err
		}
		return flow.Run(ctx, p, ui)
	}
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
		fmt.Fprintf(t.console, "[%s] %s %s\n", e.Status, e.Step, e.Message)
	}
	t.job.Event(e)
}

// WaitUser implements flow.UI. Setups from the page never wait: apiSetup allows root for adb shell
// wherever a step would otherwise need the user.
func (t *teeUI) WaitUser(ctx context.Context, msg string) error {
	return errors.New("cannot wait for the user here: " + msg)
}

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
