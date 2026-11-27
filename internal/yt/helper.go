package yt

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Starting yt-dlp costs about a second each time (Python and its imports),
// as much as finding the audio itself. So songs' audio is found by yt-dlp
// kept running as a helper: one for the song you asked for, one for the songs
// looked up ahead of time, so a lookup in the background never delays it.

const helperScript = `
import json, sys
sys.path[:0] = json.loads(sys.argv[1])
import yt_dlp
ydl = yt_dlp.YoutubeDL({"format": "bestaudio/best", "quiet": True, "no_warnings": True,
                        "noplaylist": True, "noprogress": True})
print("ready", flush=True)
for line in sys.stdin:
    vid = line.strip()
    try:
        info = ydl.extract_info("https://www.youtube.com/watch?v=" + vid, download=False)
        print(json.dumps({"url": info.get("url") or ""}), flush=True)
    except Exception as e:
        msg = str(e).strip().splitlines()
        print(json.dumps({"err": msg[-1] if msg else repr(e)}), flush=True)
`

// helper is one running yt-dlp.
type helper struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Scanner
	broken bool
}

// helpers are the two yt-dlps, started on first use; nil fields mean yt-dlp
// can't run as a helper (a single-file build), and each lookup runs it anew.
type helpers struct {
	once         sync.Once
	ytdlp        string
	now, ahead   *helper
	python, path []string
}

func newHelpers(ytdlp string) *helpers { return &helpers{ytdlp: ytdlp} }

var (
	shebang  = regexp.MustCompile(`^#!\s*(\S*python[\d.]*)`)
	execPy   = regexp.MustCompile(`exec\s+(\S*python[\d.]*)\s`)
	mainPath = regexp.MustCompile(`(\S+?)/yt_dlp/__main__\.py`)
)

// pythonFor works out how to import the yt_dlp that the yt-dlp command runs:
// its Python and the folder holding its package, if not installed.
func pythonFor(ytdlp string) (pythons, paths []string) {
	data, err := os.ReadFile(ytdlp)
	if err == nil && len(data) < 64*1024 { // a script, not a single-file build
		text := string(data)
		if m := shebang.FindStringSubmatch(text); m != nil {
			pythons = append(pythons, m[1])
		}
		if m := execPy.FindStringSubmatch(text); m != nil {
			pythons = append(pythons, m[1])
		}
		if m := mainPath.FindStringSubmatch(text); m != nil {
			p := strings.ReplaceAll(m[1], `"`, "")
			p = strings.ReplaceAll(p, "$HOME", os.Getenv("HOME"))
			paths = append(paths, p)
		}
	}
	return append(pythons, "python3"), paths
}

func (h *helpers) start() {
	h.python, h.path = pythonFor(h.ytdlp)
	h.now, h.ahead = h.spawn(), h.spawn()
}

func (h *helpers) spawn() *helper {
	path, _ := json.Marshal(h.path)
	for _, py := range h.python {
		if _, err := exec.LookPath(py); err != nil && !filepath.IsAbs(py) {
			continue
		}
		cmd := exec.Command(py, "-c", helperScript, string(path))
		in, err1 := cmd.StdinPipe()
		out, err2 := cmd.StdoutPipe()
		if err1 != nil || err2 != nil || cmd.Start() != nil {
			continue
		}
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		if sc.Scan() && sc.Text() == "ready" {
			return &helper{cmd: cmd, in: in, out: sc}
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	return nil
}

// streamURL asks a helper; ok false means no helper could answer (use the
// command instead).
func (h *helpers) streamURL(ctx context.Context, id string, urgent bool) (url string, ok bool, err error) {
	h.once.Do(h.start)
	w := h.ahead
	if urgent {
		w = h.now
	}
	if w == nil {
		return "", false, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.broken {
		return "", false, nil
	}
	type answer struct {
		URL string `json:"url"`
		Err string `json:"err"`
	}
	done := make(chan answer, 1)
	go func() {
		if _, err := fmt.Fprintln(w.in, id); err != nil || !w.out.Scan() {
			done <- answer{Err: "\x00"}
			return
		}
		var a answer
		_ = json.Unmarshal(w.out.Bytes(), &a)
		done <- a
	}()
	select {
	case a := <-done:
		switch {
		case a.Err == "\x00":
			w.broken = true
			return "", false, nil
		case a.Err != "":
			return "", true, fmt.Errorf("yt-dlp: %s", strings.TrimPrefix(a.Err, "ERROR: "))
		case a.URL == "":
			return "", true, errors.New("yt-dlp gave no audio address")
		}
		return a.URL, true, nil
	case <-ctx.Done():
		// it's stuck mid-answer: give up on this one
		w.broken = true
		_ = w.cmd.Process.Kill()
		return "", false, ctx.Err()
	}
}

func (h *helpers) close() {
	for _, w := range []*helper{h.now, h.ahead} {
		if w != nil && w.cmd.Process != nil {
			_ = w.in.Close()
			_ = w.cmd.Process.Kill()
			_ = w.cmd.Wait()
		}
	}
}

type urgentKey struct{}

// Urgent marks a lookup as wanted now (a song you pressed play on), so it
// doesn't wait behind ones made ahead of time.
func Urgent(ctx context.Context) context.Context { return context.WithValue(ctx, urgentKey{}, true) }

func isUrgent(ctx context.Context) bool { v, _ := ctx.Value(urgentKey{}).(bool); return v }
