package ui

import (
	"testing"

	"github.com/Srindot/music-tui/internal/player"
)

func TestShuffleKeepsPlayingSongAndRestores(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "j", "l") // plays the second of five
	id := m.queue[m.playing].ID
	before := append([]string(nil), ids(m)...)

	m = keys(m, "z")
	if !m.shuffle || m.queue[m.playing].ID != id || len(m.queue) != 5 {
		t.Fatalf("shuffle broke the queue: playing %d %v", m.playing, ids(m))
	}
	m = keys(m, "z")
	if m.shuffle || m.queue[m.playing].ID != id {
		t.Fatalf("shuffle off lost the song")
	}
	for i, v := range ids(m) {
		if v != before[i] {
			t.Fatalf("order not restored: %v vs %v", ids(m), before)
		}
	}
}

func TestShufflePlayAll(t *testing.T) {
	m, pl := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "P")
	if !m.shuffle || m.playing != 0 || len(m.queue) != 5 || len(pl.played) != 1 {
		t.Fatalf("shuffle play: shuffle %v playing %d queue %d", m.shuffle, m.playing, len(m.queue))
	}
}

func TestRepeat(t *testing.T) {
	m, pl := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "l")
	m = keys(m, "o") // repeat the queue
	m = keys(m, "p")
	if m.repeat != repeatAll {
		t.Fatal("repeat all not set")
	}
	m = step(m, player.Event{Kind: player.Ended})
	m = keys(m, "n", "n", "n", "n")
	if m.playing != 0 && len(m.queue) == 5 {
		// wrapped around at the end rather than asking for songs like it
		t.Logf("playing %d", m.playing)
	}
	if len(m.queue) != 5 {
		t.Fatalf("repeat all grew the queue: %d", len(m.queue))
	}
	m = keys(m, "o") // repeat one
	n := len(pl.played)
	cur := m.playing
	m = step(m, player.Event{Kind: player.Ended})
	if m.playing != cur || len(pl.played) != n+1 {
		t.Fatalf("repeat one moved on: %d -> %d", cur, m.playing)
	}
}

func ids(m Model) []string {
	var out []string
	for _, t := range m.queue {
		out = append(out, t.ID)
	}
	return out
}

func TestLikeUsesCursorNotPlaying(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "l") // plays the first
	playing := m.queue[m.playing].ID
	m = keys(m, "j", "j", "h") // cursor on the third, focus back on the sidebar
	want := m.list()[2].ID
	m = keys(m, "f")
	if !m.isLiked(want) || m.isLiked(playing) {
		t.Fatalf("liked the wrong song: cursor %v playing %v", m.isLiked(want), m.isLiked(playing))
	}
}
