// Package player plays audio with mpv, controlled over its JSON IPC socket.
package player

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Kind says what an Event reports.
type Kind int

const (
	Position Kind = iota // Value: seconds played
	Duration             // Value: length in seconds
	Paused               // On
	Volume               // Value: percent
	Loaded               // the track started playing
	Ended                // the track played to its end
	Failed               // the track couldn't be played; Err says why
)

// Event is something mpv reports.
type Event struct {
	Kind  Kind
	Value float64
	On    bool
	Err   string
}

// Player is a running mpv.
type Player struct {
	cmd  *exec.Cmd
	conn net.Conn
	dir  string
	mu   sync.Mutex // serialises writes
}

// Start runs mpv with no window, fetching tracks with ytdlp, and calls
// onEvent (from another goroutine) for what happens.
func Start(ytdlp string, volume int, onEvent func(Event)) (*Player, error) {
	if _, err := exec.LookPath("mpv"); err != nil {
		return nil, errors.New("mpv isn't installed")
	}
	dir, err := os.MkdirTemp("", "music-tui")
	if err != nil {
		return nil, err
	}
	sock := filepath.Join(dir, "mpv.sock")
	cmd := exec.Command("mpv", "--idle=yes", "--no-video", "--no-terminal", "--input-ipc-server="+sock,
		"--ytdl-format=bestaudio/best", "--script-opts=ytdl_hook-ytdl_path="+ytdlp,
		fmt.Sprintf("--volume=%d", volume), "--cache=yes", "--demuxer-max-bytes=50MiB")
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("start mpv: %w", err)
	}
	p := &Player{cmd: cmd, dir: dir}
	for i := 0; ; i++ { // mpv takes a moment to open the socket
		if p.conn, err = net.Dial("unix", sock); err == nil {
			break
		}
		if i == 50 {
			p.Close()
			return nil, fmt.Errorf("connect to mpv: %w", err)
		}
		time.Sleep(60 * time.Millisecond)
	}
	for id, prop := range []string{"time-pos", "duration", "pause", "volume"} {
		p.send("observe_property", id+1, prop)
	}
	go p.read(onEvent)
	return p, nil
}

func (p *Player) read(onEvent func(Event)) {
	sc := bufio.NewScanner(p.conn)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var m struct {
			Event  string          `json:"event"`
			Name   string          `json:"name"`
			Data   json.RawMessage `json:"data"`
			Reason string          `json:"reason"`
			Error  string          `json:"file_error"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch m.Event {
		case "property-change":
			var num float64
			var on bool
			switch m.Name {
			case "time-pos", "duration", "volume":
				if json.Unmarshal(m.Data, &num) != nil {
					continue // null: nothing loaded
				}
			case "pause":
				_ = json.Unmarshal(m.Data, &on)
			}
			kind := map[string]Kind{"time-pos": Position, "duration": Duration, "pause": Paused, "volume": Volume}[m.Name]
			onEvent(Event{Kind: kind, Value: num, On: on})
		case "file-loaded":
			onEvent(Event{Kind: Loaded})
		case "end-file":
			switch m.Reason {
			case "eof":
				onEvent(Event{Kind: Ended})
			case "error":
				onEvent(Event{Kind: Failed, Err: m.Error})
			}
		}
	}
}

func (p *Player) send(args ...any) {
	data, _ := json.Marshal(map[string]any{"command": args})
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil {
		_, _ = p.conn.Write(append(data, '\n'))
	}
}

// Pid is mpv's process id.
func (p *Player) Pid() int { return p.cmd.Process.Pid }

// Play starts url, replacing what's playing.
// A new song always starts playing: mpv would keep a pause across songs,
// leaving the screen's play and pause the wrong way round.
func (p *Player) Play(url string) {
	p.send("set_property", "pause", false)
	p.send("loadfile", url, "replace")
}

// Stop stops playing.
func (p *Player) Stop() { p.send("stop") }

// TogglePause pauses or resumes.
func (p *Player) TogglePause() { p.send("cycle", "pause") }

// Seek moves by seconds (negative: back).
func (p *Player) Seek(seconds float64) { p.send("seek", seconds, "relative") }

// SeekTo moves to a point in the track.
func (p *Player) SeekTo(seconds float64) { p.send("seek", seconds, "absolute") }

// SetNormalize evens out loud and quiet songs (EBU R128 loudnorm) when on.
func (p *Player) SetNormalize(on bool) {
	f := ""
	if on {
		f = "loudnorm=I=-16:TP=-1.5:LRA=11"
	}
	p.send("set_property", "af", f)
}

// SetSpeed sets the playback speed (1 is normal); the pitch stays.
func (p *Player) SetSpeed(x float64) { p.send("set_property", "speed", x) }

// AddVolume changes the volume by percent (mpv keeps it within 0–130).
func (p *Player) AddVolume(percent int) { p.send("add", "volume", percent) }

// Close quits mpv.
func (p *Player) Close() {
	p.send("quit")
	if p.conn != nil {
		p.conn.Close()
	}
	done := make(chan struct{})
	go func() { _ = p.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		_ = p.cmd.Process.Kill()
	}
	os.RemoveAll(p.dir)
}
