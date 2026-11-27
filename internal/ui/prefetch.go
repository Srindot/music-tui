package ui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/yt"
)

// Finding a song's audio address takes yt-dlp a couple of seconds; playing
// a known one starts at once. So addresses are found ahead of time: for the
// first search results, the song under the cursor and the next in the queue.

const (
	urlLife      = 4 * time.Hour // YouTube's addresses last about six
	maxInflight  = 4
	resolveLimit = 60 * time.Second
)

// hoverDelay is how long the cursor rests on a song before its address is
// looked up.
var hoverDelay = 300 * time.Millisecond

type stream struct {
	url string
	at  time.Time
}

type resolvedMsg struct {
	id, url string
	err     error
}

type hoverMsg struct{ seq int }

// cachedURL is t's known audio address, or "".
func (m Model) cachedURL(id string) string {
	if s, ok := m.urls[id]; ok && time.Since(s.at) < urlLife {
		return s.url
	}
	return ""
}

// prefetch finds the audio addresses of ts that aren't known or being found,
// a few at a time.
func (m *Model) prefetch(ts ...yt.Track) tea.Cmd {
	var cmds []tea.Cmd
	for _, t := range ts {
		if len(m.inflight) >= maxInflight {
			break
		}
		cmds = append(cmds, m.lookup(t, false))
	}
	return tea.Batch(cmds...)
}

// lookup finds t's audio address, unless it's known or being found already.
// urgent is for the song you pressed play on: it goes ahead of the rest and
// past the limit.
func (m *Model) lookup(t yt.Track, urgent bool) tea.Cmd {
	if m.cachedURL(t.ID) != "" || m.inflight[t.ID] {
		return nil
	}
	m.inflight[t.ID] = true
	f := m.opt.Finder
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), resolveLimit)
		defer cancel()
		if urgent {
			ctx = yt.Urgent(ctx)
		}
		url, err := f.StreamURL(ctx, t)
		return resolvedMsg{id: t.ID, url: url, err: err}
	}
}

func (m Model) resolved(msg resolvedMsg) (tea.Model, tea.Cmd) {
	delete(m.inflight, msg.id)
	if msg.err == nil {
		m.urls[msg.id] = stream{url: msg.url, at: time.Now()}
	}
	if m.waiting != msg.id {
		return m, nil
	}
	m.waiting = ""
	if m.playing < 0 || m.playing >= len(m.queue) || m.queue[m.playing].ID != msg.id {
		return m, nil
	}
	url := msg.url
	if msg.err != nil {
		url = m.queue[m.playing].URL() // let mpv try with yt-dlp itself
	}
	m.opt.Player.Play(url)
	return m, nil
}

// hovered schedules finding the address of the song the cursor rests on.
func (m *Model) hovered() tea.Cmd {
	m.hoverSeq++
	seq := m.hoverSeq
	return tea.Tick(hoverDelay, func(time.Time) tea.Msg { return hoverMsg{seq: seq} })
}

// upcoming is the next n songs of the queue.
func (m Model) upcoming(n int) []yt.Track {
	if m.playing < 0 {
		return nil
	}
	return m.queue[min(m.playing+1, len(m.queue)):min(m.playing+1+n, len(m.queue))]
}
