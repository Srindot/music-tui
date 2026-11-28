package ui

import (
	"testing"

	"github.com/Srindot/music-tui/internal/mpris"
	"github.com/Srindot/music-tui/internal/player"
)

func TestMediaKeys(t *testing.T) {
	m, pl := setup(t, nil)
	var told []mpris.State
	m.opt.OnMedia = func(s mpris.State) { told = append(told, s) }
	m.queue = tracks("m", 3)
	next, _ := m.play(0)
	m = next.(Model)

	// the desktop's play/pause toggles; "pause" does nothing when already paused
	m = step(m, MediaCommand{Action: "toggle"})
	m = step(m, player.Event{Kind: player.Paused, On: true})
	if pl.toggles != 1 || !m.paused {
		t.Fatalf("toggles %d paused %v", pl.toggles, m.paused)
	}
	m = step(m, MediaCommand{Action: "pause"})
	if pl.toggles != 1 {
		t.Fatal("paused twice")
	}
	m = step(m, MediaCommand{Action: "play"})
	if pl.toggles != 2 {
		t.Fatal("play didn't resume")
	}
	m = step(m, player.Event{Kind: player.Paused, On: false})

	// next song from a media key
	m = step(m, MediaCommand{Action: "next"})
	if m.playing != 1 {
		t.Fatalf("playing %d", m.playing)
	}
	// the desktop is told what plays
	last := told[len(told)-1]
	if !last.Has || last.Title != m.queue[1].Title || last.Paused {
		t.Fatalf("told %+v", last)
	}
}
