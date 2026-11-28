package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/mpris"
)

// Media keys and the desktop's media widgets (MPRIS) control the player
// through MediaCommand messages, and are told what plays through OnMedia.

// MediaCommand is something the desktop asked for.
type MediaCommand struct {
	Action string // play, pause, toggle, next, previous, stop, seek, position, volume
	Value  float64
}

func (m Model) mediaState() mpris.State {
	t, ok := m.current()
	if !ok {
		return mpris.State{Volume: m.volume / 100}
	}
	length := time.Duration(m.dur * float64(time.Second))
	if length <= 0 {
		length = time.Duration(t.Duration) * time.Second
	}
	return mpris.State{
		Has: true, Paused: m.paused, ID: t.ID, Title: t.Title, Artist: t.Artist, Album: t.Album,
		Art: t.Cover(), Length: length, Pos: time.Duration(m.pos * float64(time.Second)),
		Volume: m.volume / 100,
	}
}

func (m Model) media(c MediaCommand) (tea.Model, tea.Cmd) {
	p := m.opt.Player
	switch c.Action {
	case "volume":
		p.AddVolume(int(c.Value - m.volume + 0.5))
		return m, nil
	case "next":
		return m.skip(1)
	case "previous":
		return m.skip(-1)
	}
	if m.playing < 0 {
		return m, nil
	}
	switch c.Action {
	case "play":
		if m.paused {
			p.TogglePause()
		}
	case "pause":
		if !m.paused {
			p.TogglePause()
		}
	case "toggle":
		p.TogglePause()
	case "stop":
		p.Stop()
		m.playing, m.loading, m.paused = -1, false, false
	case "seek":
		p.Seek(c.Value)
	case "position":
		p.SeekTo(c.Value)
	}
	return m, nil
}
